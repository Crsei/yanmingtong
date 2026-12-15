package batch

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

type Batch struct {
	ID         string    `json:"id"`
	Department string    `json:"department"`
	Operator   string    `json:"operator"`
	Approval   string    `json:"approval"`
	CreatedAt  time.Time `json:"createdAt"`
	Counts
}

type Entry struct {
	Book      string            `json:"book"`
	Sheet     string            `json:"sheet"`
	Line      int               `json:"line"`
	Key       string            `json:"key"`
	Data      map[string]string `json:"data"`
	Meta      map[string]string `json:"meta"`
	Archived  bool              `json:"archived"`
	Files     []string          `json:"files"`
	Corrected map[string]string `json:"corrected"`
	Revision  int               `json:"revision"`
}

func (s *Service) History(ctx context.Context, offset int, q string) ([]Batch, error) {
	rows, err := s.pool.Query(ctx, `SELECT b.id::text,d.code,b.operator_name,b.approval,b.created_at,b.applied,b.archived,b.skipped FROM data_batches b JOIN departments d ON d.id=b.department_id
 WHERE $2='' OR strpos(lower(concat_ws(' ',d.code,b.id::text,b.operator_name,b.approval)),lower($2))>0 ORDER BY b.created_at DESC,b.id DESC LIMIT 51 OFFSET $1`, offset, q)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Batch, error) {
		var b Batch
		err := row.Scan(&b.ID, &b.Department, &b.Operator, &b.Approval, &b.CreatedAt, &b.Created, &b.Archived, &b.Skipped)
		return b, err
	})
}

func (s *Service) Entries(ctx context.Context, id string, offset int, q string) ([]Entry, error) {
	rows, err := s.pool.Query(ctx, `SELECT book,sheet,line,external_key,data,meta,review_only,ARRAY(SELECT e.field FROM batch_evidence e WHERE (e.department_id,e.sheet,e.external_key)=(b.department_id,b.sheet,b.external_key) ORDER BY e.field),corrected,revision
 FROM batch_row_history b WHERE b.batch_id=$1 AND ($2='' OR strpos(lower(concat_ws(' ',book,sheet,'第 '||line||' 行',external_key,data::text,corrected::text)),lower($2))>0)
 ORDER BY book,sheet,line,external_key LIMIT 51 OFFSET $3`, id, q, offset)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Entry, error) {
		var e Entry
		err := row.Scan(&e.Book, &e.Sheet, &e.Line, &e.Key, &e.Data, &e.Meta, &e.Archived, &e.Files, &e.Corrected, &e.Revision)
		return e, err
	})
}

func (s *Service) Evidence(ctx context.Context, id, sheet, key, field string) (string, []byte, error) {
	var path string
	var data []byte
	err := s.pool.QueryRow(ctx, `SELECT b.data->>e.field,e.content FROM batch_rows b JOIN batch_evidence e USING(department_id,sheet,external_key) WHERE b.batch_id=$1 AND b.sheet=$2 AND b.external_key=$3 AND e.field=$4 AND b.review_only`, id, sheet, key, field).Scan(&path, &data)
	return path, data, err
}
