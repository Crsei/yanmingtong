//go:build integration

package integration_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func nonce(t *testing.T) string {
	t.Helper()
	b := make([]byte, 16)
	_, err := rand.Read(b)
	must(t, err)
	return hex.EncodeToString(b)
}

// Listen for a readiness message rather than reserving an ephemeral port and racing to bind it.
func launch(t *testing.T, bin, readyMessage string, env ...string) string {
	t.Helper()
	cmd := exec.Command(filepath.Join(os.Getenv("B0_BIN_DIR"), bin))
	cmd.Env = append(os.Environ(), env...)
	r, w := io.Pipe()
	cmd.Stdout, cmd.Stderr = w, w
	ready := make(chan string, 1)
	var diagnostic atomic.Value
	go func() {
		scanner := bufio.NewScanner(r)
		for scanner.Scan() {
			var msg struct {
				Msg, Address, Error, SQLState, Constraint string
				Type                                      string `json:"error_type"`
				RequestID                                 string `json:"request_id"`
				Position                                  int
			}
			if json.Unmarshal(scanner.Bytes(), &msg) == nil {
				if msg.Error != "" {
					diagnostic.Store(msg.Error)
				}
				if msg.Msg == "request failed" {
					t.Logf("%s request %s: %s SQLSTATE=%s constraint=%s SQL position=%d", bin, msg.RequestID, msg.Type, msg.SQLState, msg.Constraint, msg.Position)
				}
				if msg.Msg == readyMessage {
					select {
					case ready <- msg.Address:
					default:
					}
				}
			}
		}
	}()
	must(t, cmd.Start())
	done := make(chan struct{})
	var exitErr error
	go func() { exitErr = cmd.Wait(); _ = w.Close(); close(done) }()
	t.Cleanup(func() {
		select {
		case <-done:
		default:
			_ = cmd.Process.Signal(syscall.SIGTERM)
		}
		select {
		case <-done:
			if exitErr != nil {
				t.Errorf("%s exit: %v (%v)", bin, exitErr, diagnostic.Load())
			}
		case <-time.After(8 * time.Second):
			_ = cmd.Process.Kill()
			<-done
			t.Errorf("%s did not shut down", bin)
		}
		_ = r.Close()
	})
	select {
	case x := <-ready:
		return x
	case <-done:
		t.Fatalf("%s stopped before ready: %v (%v)", bin, exitErr, diagnostic.Load())
	case <-time.After(12 * time.Second):
		t.Fatalf("%s readiness timeout (%v)", bin, diagnostic.Load())
	}
	return ""
}

func endpoint(t *testing.T) *httptest.Server {
	t.Helper()
	var upstream atomic.Pointer[httputil.ReverseProxy]
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { upstream.Load().ServeHTTP(w, r) }))
	t.Cleanup(s.Close)
	addr := launch(t, "api", "listening", "APP_ADDR=127.0.0.1:0", "APP_ORIGIN="+s.URL)
	u, err := url.Parse("http://" + addr)
	must(t, err)
	upstream.Store(httputil.NewSingleHostReverseProxy(u))
	return s
}

type browser struct {
	*http.Client
	origin, csrf string
}

func newBrowser(t *testing.T, s *httptest.Server) *browser {
	t.Helper()
	jar, err := cookiejar.New(nil)
	must(t, err)
	return &browser{Client: &http.Client{Transport: s.Client().Transport, Jar: jar, Timeout: 20 * time.Second}, origin: s.URL}
}

type reply struct {
	*http.Response
	data []byte
}

func (v reply) decode(t *testing.T, out any) { t.Helper(); must(t, json.Unmarshal(v.data, out)) }
func (b *browser) request(t *testing.T, method, path string, body any, headers map[string]string) *http.Request {
	t.Helper()
	var input io.Reader
	if body != nil {
		bs, err := json.Marshal(body)
		must(t, err)
		input = bytes.NewReader(bs)
	}
	r, err := http.NewRequest(method, b.origin+"/api/v1"+path, input)
	must(t, err)
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if method != "GET" {
		r.Header.Set("Origin", b.origin)
		if b.csrf != "" {
			r.Header.Set("X-CSRF-Token", b.csrf)
		}
	}
	for k, v := range headers {
		if v == "" {
			r.Header.Del(k)
		} else {
			r.Header.Set(k, v)
		}
	}
	return r
}
func (b *browser) call(t *testing.T, method, path string, body any, headers map[string]string, want int) reply {
	t.Helper()
	resp, err := b.Do(b.request(t, method, path, body, headers))
	must(t, err)
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	must(t, err)
	if resp.StatusCode != want {
		var problem struct {
			Code, Message, RequestID string
			Fields                   map[string]string
		}
		_ = json.Unmarshal(data, &problem)
		t.Fatalf("%s %s: got %d want %d; %s %s fields=%v request=%s", method, path, resp.StatusCode, want, problem.Code, problem.Message, problem.Fields, problem.RequestID)
	}
	return reply{resp, data}
}

type account struct {
	Identifier, UserID string
	Bindings           []struct{ BindingID, DepartmentID, Role string }
}

func accountCmd(t *testing.T, input string, args ...string) []byte {
	t.Helper()
	cmd := exec.Command(filepath.Join(os.Getenv("B0_BIN_DIR"), "account"), args...)
	cmd.Stdin = strings.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("account %s: %v (%s)", args[0], err, stderr.String())
	}
	return out
}
func fixtures(t *testing.T) ([]account, []string) {
	t.Helper()
	pw := []string{nonce(t), nonce(t), nonce(t), nonce(t)}
	data := accountCmd(t, strings.Join(pw, "\n")+"\n", "fixtures", "--prefix", "Q"+strings.ToUpper(nonce(t)[:8]))
	var result struct{ Accounts []account }
	must(t, json.Unmarshal(data, &result))
	if len(result.Accounts) != 4 {
		t.Fatal("fixture account count")
	}
	return result.Accounts, pw
}
func (b *browser) login(t *testing.T, a account, pw, bindingID string) {
	t.Helper()
	body := map[string]string{"identifier": a.Identifier, "password": pw}
	if bindingID != "" {
		body["bindingId"] = bindingID
	}
	v := b.call(t, "POST", "/sessions", body, nil, 200)
	var session struct{ UserID, BindingID, CSRFToken string }
	v.decode(t, &session)
	if session.UserID != a.UserID || session.CSRFToken == "" || (bindingID != "" && session.BindingID != bindingID) {
		t.Fatal("login identity mismatch")
	}
	b.csrf = session.CSRFToken
	for _, c := range v.Cookies() {
		if c.Name == "__Host-ymt_session" && c.Value != "" && c.Secure && c.HttpOnly && c.Path == "/" && c.Domain == "" && c.SameSite == http.SameSiteLaxMode {
			return
		}
	}
	t.Fatal("secure host-only session cookie missing")
}
func eventually(t *testing.T, what string, fn func() bool) {
	t.Helper()
	end := time.Now().Add(9 * time.Second)
	for {
		if fn() {
			return
		}
		if time.Now().After(end) {
			t.Fatal("timed out: " + what)
		}
		time.Sleep(60 * time.Millisecond)
	}
}

type inboxPage struct {
	Items []struct {
		ID, Kind, ResourceID string
		ReadAt               *time.Time
	}
	NextCursor string
}

func (b *browser) inbox(t *testing.T, suffix string) inboxPage {
	t.Helper()
	var p inboxPage
	b.call(t, "GET", "/me/notifications"+suffix, nil, nil, 200).decode(t, &p)
	return p
}

func consumeHint(ctx context.Context, b *browser, t *testing.T) (<-chan error, io.Closer) {
	t.Helper()
	req := b.request(t, "GET", "/me/notifications/stream", nil, nil).WithContext(ctx)
	resp, err := b.Do(req)
	must(t, err)
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		resp.Body.Close()
		t.Fatalf("unexpected SSE response %d", resp.StatusCode)
	}
	done := make(chan error, 1)
	go func() {
		scan := bufio.NewScanner(resp.Body)
		event := ""
		for scan.Scan() {
			line := scan.Text()
			switch {
			case strings.HasPrefix(line, "event:"):
				event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			case strings.HasPrefix(line, "data:") && event == "inbox.changed":
				if strings.TrimSpace(strings.TrimPrefix(line, "data:")) != "{}" {
					done <- fmt.Errorf("unexpected private data in stream hint")
				} else {
					done <- nil
				}
				return
			case line == "":
				event = ""
			}
		}
		done <- fmt.Errorf("stream closed before committed change: %v", scan.Err())
	}()
	return done, resp.Body
}
