package administration

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// A system administrator can register terms, not authorize a sale. The
// operator verifies the immutable version independently before release.
type offerInput struct {
	Product, Title, Currency, Approval, RefundPolicy string
	Version, Amount, DurationDays                    int
	Resources                                        []string
}

var offerCode = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)
var offerCurrency = regexp.MustCompile(`^[a-z]{3}$`)

func (s *Service) registerOffer(ctx context.Context, tx pgx.Tx, in offerInput, _ string) error {
	in.Title, in.Approval = strings.TrimSpace(in.Title), strings.TrimSpace(in.Approval)
	if !offerCode.MatchString(in.Product) || !validText(in.Title, 128) || !validText(in.Approval, 256) ||
		!offerCurrency.MatchString(in.Currency) || in.Version < 1 || in.Version > 2147483647 ||
		in.Amount < 1 || in.Amount > 99999999 || in.DurationDays < 1 || in.DurationDays > 24855 ||
		in.RefundPolicy != "revoke_any" || len(in.Resources) == 0 || len(in.Resources) > 100 {
		return rejected("请核对商品版本、报价、期限、资源、退款条款及批准件。")
	}
	for _, id := range in.Resources {
		if !registrationID(id) {
			return rejected("资源编号无效。")
		}
	}
	var id string
	err := tx.QueryRow(ctx, `WITH eligible AS (
 SELECT l.id FROM pub_live l JOIN pub_resources r ON r.id=l.id
 WHERE l.id=ANY($1::uuid[]) AND l.public_listed AND NOT l.public_full ORDER BY l.id FOR SHARE OF r
 ) INSERT INTO pub_offers(product,version,title,amount,currency,duration_seconds,refund_policy,approval_ref,resources)
 SELECT $2,$3,$4,$5,$6,$7,$8,$9,$1::uuid[] WHERE (SELECT count(*) FROM eligible)=cardinality($1::uuid[])
 RETURNING id::text`, in.Resources, in.Product, in.Version, in.Title, in.Amount, in.Currency, in.DurationDays*86400, in.RefundPolicy, in.Approval).Scan(&id)
	if err == pgx.ErrNoRows {
		return rejected("含重复、已撤下、未公开预览或已经免费开放全文的资源，请重新选择。")
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO audit_log(action,object_type,object_id,reason,version,change_summary)
 VALUES('system.offer','offer',$1,$2,$3,$4)`, id, in.Approval, in.Version, "登记游客商品（未上架）："+in.Product)
	return err
}

func offerRows(ctx context.Context, tx pgx.Tx, view string, q url.Values) ([]json.RawMessage, error) {
	keyword := strings.TrimSpace(q.Get("q"))
	offset, err := strconv.ParseInt(q.Get("offset"), 10, 32)
	if len(keyword) > 512 || offset < 0 || (err != nil && q.Get("offset") != "") {
		return nil, rejected("请核对搜索词及页码。")
	}
	sql := `SELECT jsonb_build_object('id',o.id,'product',o.product,'title',o.title,'version',o.version,'amount',o.amount,
 'currency',o.currency,'durationSeconds',o.duration_seconds,'approval',o.approval_ref,'available',o.available,
 'resources',ARRAY(SELECT jsonb_build_object('id',x.id,'title',l.title) FROM unnest(o.resources) WITH ORDINALITY x(id,n)
 LEFT JOIN pub_live l ON l.id=x.id ORDER BY x.n)) FROM pub_offers o
 WHERE $1='' OR strpos(lower(o.product||' '||o.title),lower($1))>0 ORDER BY o.product,o.version DESC LIMIT 31 OFFSET $2`
	if view == "offerResources" {
		sql = `SELECT jsonb_build_object('id',id,'title',title,'school',school,'topic',topic) FROM pub_live
 WHERE public_listed AND NOT public_full AND ($1='' OR strpos(lower(title||' '||school||' '||topic),lower($1))>0)
 ORDER BY title,id LIMIT 31 OFFSET $2`
	}
	rows, err := tx.Query(ctx, sql, keyword, offset)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
}
