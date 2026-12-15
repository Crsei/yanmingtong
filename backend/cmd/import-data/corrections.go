package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"yanmingtong/backend/internal/batch"
	"yanmingtong/backend/internal/core"
)

func registerCorrections(api *http.ServeMux, s *batch.Service) {
	api.HandleFunc("GET /private/corrections/{id}", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var before int64
		if q.Has("before") {
			var err error
			before, err = strconv.ParseInt(q.Get("before"), 10, 32)
			if err != nil || before <= 0 {
				correctionError(w, core.Fail(400, "cursor", "更正记录页码无效"))
				return
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		row, err := s.CorrectionHistory(ctx, r.PathValue("id"), q.Get("sheet"), q.Get("key"), int(before))
		if err != nil {
			correctionError(w, err)
			return
		}
		reply(w, row)
	})
	change := func(commit bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || kind != "application/json" {
				correctionError(w, core.Fail(415, "format", "更正数据须采用 JSON 格式"))
				return
			}
			var in batch.Correction
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
			dec.DisallowUnknownFields()
			if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
				correctionError(w, core.Fail(400, "input", "更正数据格式不正确或过长"))
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
			defer cancel()
			result, err := s.Correct(ctx, r.PathValue("id"), in, commit)
			if err != nil {
				correctionError(w, err)
				return
			}
			reply(w, result)
		}
	}
	api.HandleFunc("POST /private/corrections/{id}/preview", change(false))
	api.HandleFunc("POST /private/corrections/{id}/commit", change(true))
}

func correctionError(w http.ResponseWriter, err error) {
	var p *core.Problem
	if !errors.As(err, &p) {
		p = core.Fail(500, "correction", "更正操作未完成，请重新打开记录核对并检查数据库服务。")
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(p.Status)
	reply(w, map[string]string{"error": p.Message})
}
