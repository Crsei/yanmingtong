package administration

import (
	"context"
	"encoding/json"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/core"
	"yanmingtong/backend/internal/identity"
)

// RegisterLocal belongs only on the isolated import-data mux behind its
// loopback, exact-origin and operator bearer checks. It never accepts sessions.
func RegisterLocal(api *http.ServeMux, pool *pgxpool.Pool) {
	s := New(pool, identity.New(pool))
	api.HandleFunc("GET /private/admin/{view}", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		items, err := read(ctx, pool, r.PathValue("view"), r.URL.Query())
		if err != nil {
			p := problem(err)
			if p.Status == http.StatusNotFound {
				http.NotFound(w, r)
				return
			}
			localError(w, p)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(items)
	})
	for command, apply := range commands {
		api.HandleFunc("POST /private/admin/"+command, func(w http.ResponseWriter, r *http.Request) {
			var msg struct {
				Operator string          `json:"operator"`
				Reason   string          `json:"reason"`
				Data     json.RawMessage `json:"data"`
			}
			kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if kind != "application/json" || !decode(http.MaxBytesReader(w, r.Body, 64<<10), &msg) || msg.Data == nil {
				localError(w, rejected("提交内容格式不正确"))
				return
			}
			msg.Operator = strings.TrimSpace(msg.Operator)
			msg.Reason = strings.TrimSpace(msg.Reason)
			if !validText(msg.Operator, 64) || !validReason(msg.Reason) {
				localError(w, rejected("请填写真实经办人和已核实的审批依据。"))
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
			defer cancel()
			err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `SELECT set_config('ymt.operator_name',$1,true)`, msg.Operator); err != nil {
					return err
				}
				return apply(s, ctx, tx, msg.Data, msg.Reason)
			})
			if err != nil {
				localError(w, problem(err))
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
	}
}

func localError(w http.ResponseWriter, p *core.Problem) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": p.Message})
}
