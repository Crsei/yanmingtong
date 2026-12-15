// Package wecom sends only a fixed login hint. Neither notification data nor
// recipient identifiers are accepted by the outbound transport.
package wecom

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"yanmingtong/backend/internal/inbox"
)

const endpoint = "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key="

var (
	invalid = errors.New("企业微信提醒配置无效")
	keyForm = regexp.MustCompile(`^[a-zA-Z0-9_-]{20,128}$`)
	client  = &http.Client{
		Timeout:       4 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			TLSHandshakeTimeout:    3 * time.Second,
			IdleConnTimeout:        30 * time.Second,
			MaxResponseHeaderBytes: 8192,
		},
	}
)

type group struct {
	Department string   `json:"departmentId"`
	Bindings   []string `json:"bindingIds"`
	Key        string   `json:"key"`
}

func canonicalID(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && id != uuid.Nil && id.String() == s
}

func FromEnv() ([]inbox.AlertRoute, error) {
	return routes(os.Getenv("YMT_WECOM_ROUTES"), os.Getenv("YMT_WECOM_ORIGIN"), client)
}

func routes(raw, origin string, httpClient *http.Client) ([]inbox.AlertRoute, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var groups []group
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&groups) != nil || dec.Decode(new(any)) != io.EOF || len(groups) == 0 || len(groups) > 64 {
		return nil, invalid
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || origin != "https://"+u.Host {
		return nil, invalid
	}
	body, err := json.Marshal(map[string]any{
		"msgtype": "text",
		"text": map[string]string{
			"content": "【研明通】有新的站内通知。请登录研明通，切换到相应身份，进入「消息通知」（学生为「系统通知」）查看。\n" + origin + "/inbox",
		},
	})
	if err != nil || len(body) > 2048 {
		return nil, invalid
	}
	seenKeys := make(map[string]bool)
	seenBindings := make(map[string]bool)
	out := make([]inbox.AlertRoute, 0, len(groups))
	for _, g := range groups {
		keyID := strings.ToLower(g.Key)
		if !canonicalID(g.Department) || !keyForm.MatchString(g.Key) || seenKeys[keyID] || len(g.Bindings) == 0 {
			return nil, invalid
		}
		seenKeys[keyID] = true
		for _, id := range g.Bindings {
			if !canonicalID(id) || seenBindings[id] {
				return nil, invalid
			}
			seenBindings[id] = true
		}
		// Reordering grants must not reset the activation boundary or retries.
		slices.Sort(g.Bindings)
		digest := sha256.Sum256([]byte(g.Department + ":" + strings.Join(g.Bindings, ",") + ":" + g.Key))
		out = append(out, inbox.AlertRoute{
			Fingerprint:  hex.EncodeToString(digest[:]),
			DepartmentID: g.Department,
			BindingIDs:   g.Bindings,
			Send:         sender(httpClient, endpoint+g.Key, body),
		})
	}
	return out, nil
}

// Keep the secret inside the closure. In particular, *url.Error contains the
// full URL and an upstream error body may echo it; neither leaves this package.
func sender(c *http.Client, address string, body []byte) func(context.Context) bool {
	return func(ctx context.Context) bool {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
		if err != nil {
			return false
		}
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
		resp, err := c.Do(req)
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return false
		}
		var reply struct {
			Code *int `json:"errcode"`
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
		return err == nil && len(data) <= 4096 && json.Unmarshal(data, &reply) == nil && reply.Code != nil && *reply.Code == 0
	}
}
