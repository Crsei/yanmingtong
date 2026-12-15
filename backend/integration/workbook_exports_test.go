//go:build integration

package integration_test

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"mime"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/exports"
	"yanmingtong/backend/internal/finance"
)

// Read actual downloaded cells, not a parallel JSON endpoint. Assert that no
// data cell became an executable formula, including in the scope worksheet.
func workbookRows(t *testing.T, r reply) [][]string {
	t.Helper()
	disposition, params, err := mime.ParseMediaType(r.Header.Get("Content-Disposition"))
	must(t, err)
	if disposition != "attachment" || !strings.HasSuffix(params["filename"], ".xlsx") ||
		r.Header.Get("Content-Type") != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" ||
		r.Header.Get("Cache-Control") != "no-store" || r.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("unsafe or invalid Excel download headers")
	}
	z, err := zip.NewReader(bytes.NewReader(r.data), int64(len(r.data)))
	must(t, err)
	var result [][]string
	for _, path := range []string{"[Content_Types].xml", "_rels/.rels", "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/styles.xml", "xl/worksheets/sheet1.xml", "xl/worksheets/sheet2.xml"} {
		f, err := z.Open(path)
		must(t, err)
		data, err := io.ReadAll(f)
		must(t, err)
		must(t, f.Close())
		var sheet struct {
			Rows []struct {
				Cells []struct {
					Formula *string `xml:"f"`
					Text    string  `xml:"is>t"`
					Value   string  `xml:"v"`
				} `xml:"c"`
			} `xml:"sheetData>row"`
		}
		must(t, xml.Unmarshal(data, &sheet))
		if bytes.Contains(data, []byte("example.invalid")) || bytes.Contains(data, []byte("internal-progress")) {
			t.Fatal("private proof or notes leaked into the workbook")
		}
		for _, row := range sheet.Rows {
			var cells []string
			for _, cell := range row.Cells {
				if cell.Formula != nil {
					t.Fatalf("executable formula in %s", path)
				}
				cells = append(cells, cell.Text+cell.Value)
			}
			if path == "xl/worksheets/sheet1.xml" {
				result = append(result, cells)
			}
		}
	}
	return result
}

func TestB6WorkbookExports(t *testing.T) {
	ctx := t.Context()
	db, err := pgxpool.New(ctx, os.Getenv("B0_TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(db.Close)
	g := endpoint(t)
	dept := "XL" + strings.ToUpper(nonce(t)[:8])
	sales := provision(t, g, dept, "sales")
	peer := provision(t, g, dept, "sales")
	advisor := provision(t, g, dept, "advisor")
	academic := provision(t, g, dept, "academic")
	teacher := provision(t, g, dept, "teacher")
	director := provision(t, g, dept, "director")
	fin := director.addRole(t, g, dept, "finance")
	other := provision(t, g, dept+"X", "finance")
	major := b5pID(t, db, `SELECT id FROM majors WHERE department_id=$1 AND code='STUDY'`, sales.dept)
	publish(t, policyInput(sales.dept, "sales", "workbook", "2022-01-01", "0.01"), true)
	const name = `=SUM(1,2)&<学生>`
	lead := newLead(t, sales, name, "入学核对", teacher.UserID, "")
	plan := decodeB1[acquisition.PlanView](t, sales.call(t, "PUT", "/sales/leads/"+lead.ID+"/plan", acquisition.PlanInput{
		ExpectedVersion: lead.Version,
		ServiceProfile:  acquisition.ServiceProfile{MajorID: major, AdvisorID: advisor.UserID, ClassType: "规划", Cohort: "2022"},
		DeliveryItems:   []acquisition.Delivery{{Deliverable: acquisition.Deliverable{Content: "研究论文", Target: "初稿", Status: "open"}}},
	}, nil, 200))
	lead.Version = plan.Version
	original := startOriginal(t, sales, lead.ID)
	original.finish(t, sales)
	signed := decodeB1[acquisition.SignResult](t, sales.call(t, "POST", signPath(lead.ID), signCommand(lead, original.ID), idKey(nonce(t)), 201))
	sid, task := signed.StudentID, plan.DeliveryItems[0].ID
	b5pExec(t, db, `CALL edu_set_teacher_eligibility($1,'paper',true,'isolated workbook')`, teacher.grant)
	b5pExec(t, db, `UPDATE edu_services SET kind='paper',teacher_binding_id=$2,version=version+1 WHERE id=$1`, task, teacher.grant)
	progress := b5pID(t, db, `INSERT INTO edu_progress_facts(delivery_id,teacher_id,percent,description,service_progress) VALUES($1,$2,45,'internal-progress','active') RETURNING id`, task, teacher.UserID)
	lesson := b5pID(t, db, `INSERT INTO edu_lesson_facts(delivery_id,student_id,teacher_id,occurred_on,started_at,ended_at,minutes,units,category,progress_id,proof_url) VALUES($1,$2,$3,'2022-07-01','2022-06-30 16:30Z','2022-06-30 17:45Z',75,1.25,'paper',$4,'https://example.invalid/private') RETURNING id`, task, sid, teacher.UserID, progress)
	for _, payment := range [][2]string{{"2022-06-30", "99.25"}, {"2022-07-01", "50.50"}} {
		fin.call(t, "POST", "/finance/contracts/"+signed.ContractID+"/receipts", finance.ReceiptInput{
			Key: nonce(t), Amount: payment[1], ReceivedOn: payment[0], DueOn: "2022-08-01", Company: "+收款公司", AccountType: "public", EvidenceID: b4File(t, fin),
		}, nil, 201)
	}

	const endpoint = "/exports/workbook"
	download := func(who member, in exports.Input, n int) [][]string {
		t.Helper()
		rows := workbookRows(t, who.call(t, "POST", endpoint, in, nil, 200))
		if len(rows) != n+1 {
			t.Fatalf("%s: expected %d records plus header, got %d rows", in.Kind, n, len(rows))
		}
		return rows
	}
	roster := exports.Input{Kind: "students"}
	if rows := download(sales, roster, 1); !slices.Contains(rows[0], "学生姓名") || !slices.Contains(rows[1], name) || !slices.Contains(rows[1], sid) {
		t.Fatal("student roster lost an identifier, Chinese header or literal formula-like name")
	}
	download(peer, roster, 0)
	download(other, exports.Input{Kind: "students", StudentID: sid}, 0)
	contract := exports.Input{Kind: "contracts", Month: "2022-06"}
	if row := download(sales, contract, 1)[1]; !slices.Contains(row, signed.ContractID) || !slices.Contains(row, "149.75") || !slices.Contains(row, "850.45") || slices.Contains(row, "+收款公司") {
		t.Fatal("contract balances or receipt privacy diverged from the student contract projection")
	}
	download(peer, contract, 0)
	download(other, contract, 0)
	download(fin, exports.Input{Kind: "contracts", Year: "2023"}, 0)
	receipts := exports.Input{Kind: "receipts", Month: "2022-06"}
	if row := download(fin, receipts, 1)[1]; !slices.Contains(row, "99.25") || !slices.Contains(row, "+收款公司") {
		t.Fatal("receipt period or company not preserved")
	}
	download(other, receipts, 0)
	lessons := exports.Input{Kind: "lessons", Month: "2022-07", StudentID: sid}
	for _, who := range []member{teacher, advisor, academic} {
		if row := download(who, lessons, 1)[1]; !slices.Contains(row, lesson) || !slices.Contains(row, "1.25") || !slices.Contains(row, "75") {
			t.Fatal("lesson business date or recorded units lost")
		}
	}
	download(fin, lessons, 0) // Not submitted for verification.
	b5pExec(t, db, `CALL edu_set_teacher_eligibility($1,'paper',false,'isolated revocation')`, teacher.grant)
	download(teacher, lessons, 0)
	b5pExec(t, db, `UPDATE edu_plans SET advisor_binding_id=NULL,version=version+1 WHERE lead_id=$1`, lead.ID)
	download(advisor, lessons, 0)
	download(advisor, roster, 0)

	summary := exports.Input{Kind: "finance", Month: "2022-06"}
	performance := decodeB1[finance.Performance](t, director.call(t, "GET", "/management/performance?month=2022-06", nil, nil, 200))
	if len(performance.Currencies) != 1 {
		t.Fatal("expected isolated currency totals")
	}
	c := performance.Currencies[0]
	want := []string{c.Currency, c.Receivable, c.Outstanding, c.Received, c.Accrued, c.Paid, c.Estimated, c.CashBalance}
	for _, who := range []member{director, fin} {
		if got := download(who, summary, 1)[1]; !slices.Equal(got, want) {
			t.Fatalf("workbook totals %v differ from report %v", got, want)
		}
	}
	download(other, summary, 0)
	director.call(t, "POST", endpoint, receipts, nil, 403) // Same user, different binding.
	academic.call(t, "POST", endpoint, contract, nil, 403)
	sales.call(t, "POST", endpoint, summary, nil, 403)
	fin.call(t, "POST", endpoint, summary, map[string]string{"X-CSRF-Token": ""}, 403)
	fin.call(t, "POST", endpoint, map[string]string{"kind": "receipts", "departmentId": other.dept}, nil, 422)
	for _, bad := range []exports.Input{{Kind: "students", Year: "2022"}, {Kind: "finance", StudentID: sid}, {Kind: "receipts", Month: "2022-06", Year: "2022"}, {Kind: "contracts", Month: "0000-01"}} {
		fin.call(t, "POST", endpoint, bad, nil, 422)
	}
	b5pExec(t, db, `INSERT INTO preview_grants(admin_binding_id,target_binding_id) VALUES($1,$2)`, other.grant, fin.grant)
	other.call(t, "POST", endpoint, receipts, nil, 403)
	other.call(t, "POST", "/sessions/preview", map[string]string{"bindingId": fin.grant}, nil, 204)
	var me struct{ CSRFToken string }
	other.call(t, "GET", "/me", nil, nil, 200).decode(t, &me)
	other.csrf = me.CSRFToken
	other.call(t, "POST", endpoint, receipts, nil, 403)
	var audit int
	must(t, db.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE actor_id=$1 AND binding_id=$2 AND role='finance'
 AND action='export.workbook' AND object_type='workbook' AND object_id='receipts' AND reason LIKE '%2022-06%数据行=1%'`, fin.UserID, fin.grant).Scan(&audit))
	if audit != 1 {
		t.Fatalf("expected one successful scoped receipt export in audit, got %d", audit)
	}
}
