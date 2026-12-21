//go:build integration

package integration_test

import "testing"

func TestB0AdminStudentBalances(t *testing.T) {
	ctx := t.Context()
	db := pilotDatabase(t)
	g := endpoint(t)
	seller := provision(t, g, "BALANCES", "sales")
	teacher := provision(t, g, "BALANCES", "teacher")
	fin := provision(t, g, "BALANCES", "finance")
	seedPilot(t, db, seller, teacher, 1, 1) // CNY 1000.25 contract and one unpriced legacy lesson.
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := db.Exec(ctx, sql, args...)
		must(t, err)
	}
	var delivery string
	must(t, db.QueryRow(ctx, `SELECT delivery_id FROM edu_lesson_facts`).Scan(&delivery))
	for _, currency := range []string{"CNY", "USD"} {
		image := studyPhoto(t, teacher.browser, teacher.dept, "task_evidence", delivery)
		exec(`WITH progress AS (
		 INSERT INTO edu_progress_facts(delivery_id,teacher_id,percent,description,service_progress)
		 VALUES ($1,$2,80,'review','review') RETURNING id,teacher_id,delivery_id)
		 INSERT INTO edu_lesson_facts(delivery_id,student_id,teacher_id,occurred_on,minutes,units,category,progress_id,
		 proof_url,attendance_file_id,recorded_by_teacher,entry_category,teacher_quote)
		 SELECT p.delivery_id,s.id,p.teacher_id,'2022-07-05',60,1,'paper',p.id,'https://example.invalid/lesson',$3,$4,'论文',
		 jsonb_build_object('currency',$5::text,'amount','44.1234') FROM progress p CROSS JOIN acq_students s`,
			delivery, teacher.UserID, image, teacher.grant, currency)
	}
	for _, amount := range []string{"10.25", "15.75"} {
		exec(`INSERT INTO fin_receipts(contract_id,posted_by,request_key,amount,received_on,account_type,company,evidence_id)
		 SELECT id,$1,$2,$3::numeric,'2022-06-20','public','test',$4 FROM acq_contracts`, fin.UserID, nonce(t), amount, b4File(t, fin))
	}
	assertBalance := func(currency, verified, unverified string, profit any, unknown int) {
		t.Helper()
		var ok bool
		must(t, db.QueryRow(ctx, `SELECT contract_amount=CASE currency WHEN 'CNY' THEN 1000.25 ELSE 0 END
		 AND received=CASE currency WHEN 'CNY' THEN 26 ELSE 0 END AND lesson_cost=44.1234
		 AND verified_cost=$2::numeric AND unverified_lesson_cost=$3::numeric
		 AND estimated_profit IS NOT DISTINCT FROM $4::numeric AND unknown_lesson_count=$5
		 FROM fin_student_balances_by_currency WHERE currency=$1`, currency, verified, unverified, profit, unknown).Scan(&ok))
		if !ok {
			t.Fatalf("unexpected %s balances: want verified %s, unverified %s, profit %v, unknown %d", currency, verified, unverified, profit, unknown)
		}
	}
	assertBalance("CNY", "0", "44.1234", nil, 1)
	exec(`INSERT INTO fin_policies(department_id,kind,category,track,version,approval_ref,valid_from,valid_until,
	 currency,rate,digits,rounding,allow_partial,allow_cross_month,minutes_per_unit)
	 VALUES($1,'lesson','paper','engineering','1','fixture','2022-01-01','2023-01-01','CNY',60,4,'half_up',true,false,60)`, teacher.dept)
	exec(`WITH claims AS (
	 INSERT INTO fin_claims(department_id,student_id,payee_id,creator_id,creator_binding_id,kind,category,source_id,policy_id,
	 occurred_on,currency,direction,base_units,unit_rate,revision,state)
	 SELECT p.department_id,l.student_id,l.teacher_id,l.teacher_id,$1,'lesson','paper',l.id,p.id,l.occurred_on,'CNY','out',1,60,2,
	 CASE WHEN l.teacher_quote IS NULL THEN 'verified' ELSE 'pending' END
	 FROM edu_recorded_lessons l CROSS JOIN fin_policies p WHERE l.teacher_quote IS NULL OR l.teacher_quote->>'currency'='CNY'
	 RETURNING id)
	 INSERT INTO fin_revisions(claim_id,revision,units,amount,description,evidence_id)
	 SELECT id,n,1,CASE n WHEN 1 THEN 60 ELSE 50.25 END,'fixture',$2 FROM claims CROSS JOIN generate_series(1,2) n`, teacher.grant, b4File(t, teacher))
	assertBalance("CNY", "50.25", "44.1234", "905.8766", 0)
	exec(`UPDATE fin_claims SET state='verified' WHERE state='pending'`)
	assertBalance("CNY", "100.50", "0", "899.75", 0)
	assertBalance("USD", "0", "44.1234", nil, 0)
}
