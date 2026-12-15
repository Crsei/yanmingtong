package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"time"

	"yanmingtong/backend/internal/acquisition"
	"yanmingtong/backend/internal/bootstrap"
	"yanmingtong/backend/internal/domain"
	"yanmingtong/backend/internal/httpapi"
	"yanmingtong/backend/internal/identity"
)

func main() { bootstrap.Main("api", run) }

func run(ctx context.Context) error {
	origin, err := bootstrap.Origin()
	if err != nil {
		return err
	}
	pool, err := bootstrap.Database(ctx)
	if err != nil {
		return err
	}
	defer pool.Close()
	objects, jobs, err := bootstrap.Services(pool)
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	api := httpapi.New(identity.New(pool), objects, jobs, acquisition.New(pool, objects, jobs), &domain.Store{DB: pool, Jobs: jobs}, origin)
	if raw := os.Getenv("APP_TRUSTED_PROXY"); raw != "" {
		proxy, err := netip.ParseAddr(raw)
		if err != nil || proxy.Zone() != "" {
			return errors.New("APP_TRUSTED_PROXY must be one exact proxy IP address")
		}
		api = forwardedClient(api, proxy.Unmap())
	}
	mux.Handle("/api/v1/", api)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		probe, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		w.Header().Set("Cache-Control", "no-store")
		if pool.Ping(probe) != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintln(w, `{"status":"ok"}`)
	})
	addr := os.Getenv("APP_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second,
		IdleTimeout: 90 * time.Second, MaxHeaderBytes: 32 << 10, BaseContext: func(net.Listener) context.Context { return ctx }}
	result := make(chan error, 1)
	go func() { result <- srv.Serve(ln) }()
	slog.Info("listening", "address", ln.Addr().String())
	select {
	case <-ctx.Done():
		drain, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(drain)
	case err := <-result:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// A client cannot choose its own login rate-limit bucket. Only an explicitly
// trusted direct peer may supply the single address overwritten by the gateway.
func forwardedClient(next http.Handler, trusted netip.Addr) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		if err == nil && peer.Addr().Unmap() == trusted {
			if h := r.Header.Values("X-Real-IP"); len(h) == 1 {
				if ip, err := netip.ParseAddr(h[0]); err == nil && ip.Zone() == "" {
					r.RemoteAddr = netip.AddrPortFrom(ip.Unmap(), 0).String()
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}
