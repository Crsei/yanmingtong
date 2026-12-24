package inbox

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"yanmingtong/backend/internal/core"
)

// One LISTEN connection per API process while it has subscribers, outside the
// request pool. Never hold a DB connection while authenticating or writing SSE.
// The hub only routes wakeups; each request owns its writer and auth callback.
type hub struct {
	config *pgx.ConnConfig
	mu     sync.Mutex
	feed   *feed
}

type feed struct {
	cancel context.CancelFunc
	ready  chan struct{} // the server has committed LISTEN
	done   chan struct{} // connection lost: reconnect + REST, never trust a gap
	users  map[string]map[chan struct{}]struct{}
}

func (h *hub) subscribe(a core.Actor, scoped bool) (*feed, <-chan struct{}, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	f := h.feed
	if f == nil {
		ctx, cancel := context.WithCancel(context.Background())
		f = &feed{cancel: cancel, ready: make(chan struct{}), done: make(chan struct{}), users: make(map[string]map[chan struct{}]struct{})}
		h.feed = f
		go h.listen(ctx, f)
	}
	ch := make(chan struct{}, 1)
	keys := []string{a.UserID + ":" + a.BindingID, a.UserID}
	if scoped {
		keys = keys[:1]
	}
	for _, key := range keys {
		if f.users[key] == nil {
			f.users[key] = make(map[chan struct{}]struct{})
		}
		f.users[key][ch] = struct{}{}
	}
	return f, ch, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, key := range keys {
			delete(f.users[key], ch)
			if len(f.users[key]) == 0 {
				delete(f.users, key)
			}
		}
		if len(f.users) == 0 {
			if h.feed == f {
				h.feed = nil
			}
			f.cancel()
		}
	}
}

func (h *hub) listen(ctx context.Context, f *feed) {
	defer func() {
		h.mu.Lock()
		if h.feed == f {
			h.feed = nil
		}
		close(f.done)
		h.mu.Unlock()
	}()
	setup, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := pgx.ConnectConfig(setup, h.config)
	if err != nil {
		return
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()
	if _, err := conn.Exec(setup, "LISTEN ymt_inbox_changed"); err != nil {
		return
	}
	cancel()
	close(f.ready)
	for {
		note, err := conn.WaitForNotification(ctx)
		if err != nil {
			if ctx.Err() == nil {
				slog.Warn("inbox listener disconnected; closing streams for resync")
			}
			return
		}
		h.mu.Lock()
		for ch := range f.users[note.Payload] {
			// Coalescing is safe: an event invalidates the whole REST view.
			select {
			case ch <- struct{}{}:
			default:
			}
		}
		h.mu.Unlock()
	}
}

const (
	syncFrame   = "retry: 1000\nevent: inbox.sync\ndata: {}\n\n"
	changeFrame = "event: inbox.changed\ndata: {}\n\n"
	heartbeat   = ": keep-alive\n\n"
)

// Stream sends an unconditional sync hint on every connection, including on
// listener loss/reconnect. Only REST carries records or durable read state.
// Errors are returned only before committing the HTTP response.
func (s *Service) Stream(ctx context.Context, a core.Actor, authorized func(context.Context) bool, w http.ResponseWriter) error {
	f, changed, unsubscribe := s.live.subscribe(a, bindingOnly(ctx))
	defer unsubscribe()
	select {
	case <-ctx.Done():
		return nil
	case <-f.done:
		return core.Fail(http.StatusServiceUnavailable, "inbox_unavailable", "Notification stream unavailable.")
	case <-f.ready:
	}
	active := func() bool {
		check, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		return authorized(check)
	}
	if !active() {
		return core.Fail(http.StatusUnauthorized, "unauthorized", "Session expired.")
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	send := func(frame string) bool {
		// Don't let a stalled client hold request resources indefinitely.
		_ = rc.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, err := io.WriteString(w, frame)
		if err != nil || rc.Flush() != nil {
			return false
		}
		_ = rc.SetWriteDeadline(time.Time{})
		return true
	}
	if !send(syncFrame) {
		return nil
	}
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		var frame string
		select {
		case <-ctx.Done():
			return nil
		case <-f.done:
			return nil
		case <-tick.C:
			frame = heartbeat
		case <-changed:
			frame = changeFrame
		}
		if !active() || !send(frame) {
			return nil
		}
	}
}
