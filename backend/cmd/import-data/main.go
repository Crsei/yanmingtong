// Command import-data is deliberately separate from the normal API. It has
// operator privileges including grants and pricing, never a browser session.
package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"yanmingtong/backend/internal/administration"
	"yanmingtong/backend/internal/batch"
	"yanmingtong/backend/internal/bootstrap"
)

//go:embed web
var ui embed.FS

func main() { bootstrap.Main("import-data", run) }
func run(ctx context.Context) error {
	addr := flag.String("listen", "127.0.0.1:8091", "loopback address; :8091 only in a loopback-published container")
	templates := flag.String("templates", "../docs/数据收集/研明通-分岗填报包.zip", "approved workbook bundle")
	flag.Parse()
	host, _, err := net.SplitHostPort(*addr)
	if err != nil || host != "" && host != "127.0.0.1" && host != "::1" {
		return errors.New("只支持本机回环地址或容器内部端口")
	}
	if _, err = os.Stat(*templates); err != nil {
		return errors.New("请用 -templates 指定分岗填报包路径")
	}
	pool, err := bootstrap.Database(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	if _, err = pool.Exec(ctx, `SELECT l.operator_name,l.change_summary,a.binding_id FROM audit_log l CROSS JOIN system_administrators a LIMIT 0`); err != nil {
		return errors.New("请先执行数据库迁移 setup db-up")
	}
	objects, jobs, err := bootstrap.Services(pool)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	defer ln.Close()
	name := "localhost:" + strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	token := os.Getenv("YMT_IMPORT_KEY")
	if token == "" {
		info, err := os.Stdout.Stat()
		if err != nil || info.Mode()&os.ModeCharDevice == 0 {
			return errors.New("请在独立交互终端启动，勿将访问口令输出至日志")
		}
		var secret [32]byte
		rand.Read(secret[:])
		token = hex.EncodeToString(secret[:])
		fmt.Printf("本机导入入口（勿转发，退出进程即失效）：http://%s/#%s\n", name, token)
	} else if len(token) < 32 || strings.TrimSpace(token) != token {
		return errors.New("YMT_IMPORT_KEY 需要至少 32 位随机字符")
	} else {
		fmt.Printf("本机导入入口：http://%s/\n", name)
	}
	srv := &http.Server{Handler: handler(batch.New(pool, objects, jobs), pool, name, token, *templates), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 3 * time.Minute, IdleTimeout: time.Minute, MaxHeaderBytes: 16 << 10, BaseContext: func(net.Listener) context.Context { return ctx }}
	stopped := make(chan error, 1)
	go func() { stopped <- srv.Serve(ln) }()
	select {
	case <-ctx.Done():
		drain, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return srv.Shutdown(drain)
	case err := <-stopped:
		return err
	}
}

func handler(s *batch.Service, pool *pgxpool.Pool, host, token, templates string) http.Handler {
	mux := http.NewServeMux()
	root, _ := fs.Sub(ui, "web")
	assets := http.FileServerFS(root)
	for _, route := range []string{"GET /{$}", "GET /app.js", "GET /style.css", "GET /admin.js", "GET /rules.js", "GET /admin.css", "GET /corrections.js", "GET /corrections.css"} {
		mux.Handle(route, assets)
	}
	mux.HandleFunc("GET /templates.zip", func(w http.ResponseWriter, r *http.Request) {
		download(w, "研明通-分岗填报包.zip")
		http.ServeFile(w, r, templates)
	})
	api := http.NewServeMux()
	administration.RegisterLocal(api, pool)
	registerCorrections(api, s)
	api.HandleFunc("GET /private/access", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	busy := make(chan struct{}, 1)
	process := func(w http.ResponseWriter, r *http.Request) {
		select {
		case busy <- struct{}{}:
			defer func() { <-busy }()
		default:
			reply(w, batch.Report{Error: "正在处理其他文件，请稍后重试"})
			return
		}
		inputs, opts, err := readUpload(w, r)
		if err != nil {
			reply(w, batch.Report{Error: err.Error()})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
		defer cancel()
		reply(w, s.Process(ctx, inputs, opts, r.URL.Path == "/private/commit"))
	}
	api.HandleFunc("POST /private/preview", process)
	api.HandleFunc("POST /private/commit", process)
	history := func(w http.ResponseWriter, r *http.Request) {
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		q := r.URL.Query().Get("q")
		id := r.PathValue("id")
		if offset < 0 || len(q) > 1024 || (id != "" && uuid.Validate(id) != nil) {
			http.Error(w, "查询条件不正确", 400)
			return
		}
		var items any
		var err error
		if id == "" {
			items, err = s.History(r.Context(), offset, q)
		} else {
			items, err = s.Entries(r.Context(), id, offset, q)
		}
		if err != nil {
			http.Error(w, "无法读取批次", 500)
			return
		}
		reply(w, items)
	}
	api.HandleFunc("GET /private/history", history)
	api.HandleFunc("GET /private/history/{id}", history)
	api.HandleFunc("GET /private/history/{id}/attachment", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		name, data, err := s.Evidence(r.Context(), r.PathValue("id"), q.Get("sheet"), q.Get("key"), q.Get("field"))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		download(w, path.Base(name))
		w.Write(data)
	})
	mux.Handle("/private/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			http.Error(w, "需要本次操作口令", 401)
			return
		}
		api.ServeHTTP(w, r)
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; object-src 'none'; form-action 'none'; frame-ancestors 'none'")
		origin := r.Header.Get("Origin")
		if r.Host != host || (origin != "" || r.Method == "POST") && origin != "http://"+host {
			http.Error(w, "仅允许本机同源访问", 403)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
func download(w http.ResponseWriter, name string) {
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
}
func reply(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(value)
}

func readUpload(w http.ResponseWriter, r *http.Request) ([]batch.Input, batch.Options, error) {
	var opts batch.Options
	var files []batch.Input
	bad := errors.New("请提供有效的 XLSX 或 ZIP 文件，合计上限 128 MiB")
	// Stream the multipart envelope; no uncontrolled temp files on the host or
	// scratch image, and no database connection occupied while uploading.
	r.Body = http.MaxBytesReader(w, r.Body, 129<<20)
	parts, err := r.MultipartReader()
	if err != nil {
		return nil, opts, bad
	}
	fields := map[string]string{}
	remaining := 128 << 20
	for range 48 {
		p, err := parts.NextPart()
		if err == io.EOF && len(files) > 0 {
			opts = batch.Options{Operator: fields["operator"], Approval: fields["approval"], Confirm: fields["department"], Digest: fields["digest"], Roles: map[string]string{}}
			for _, role := range []string{"academic", "finance"} {
				if v := fields[role]; v != "" {
					opts.Roles[role] = v
				}
			}
			return files, opts, nil
		}
		if err != nil {
			return nil, opts, bad
		}
		if p.FormName() == "files" && p.FileName() != "" {
			data, err := io.ReadAll(io.LimitReader(p, int64(remaining)+1))
			if err != nil || len(data) > remaining || len(data) == 0 {
				return nil, opts, bad
			}
			remaining -= len(data)
			files = append(files, batch.Input{Name: p.FileName(), Data: data})
			continue
		}
		data, err := io.ReadAll(io.LimitReader(p, 2049))
		if err != nil || len(data) > 2048 {
			return nil, opts, bad
		}
		fields[p.FormName()] = strings.TrimSpace(string(data))
	}
	return nil, opts, bad
}
