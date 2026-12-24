//go:build e2e || load

package e2e

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

type client struct {
	base  string
	http  *http.Client
	token string
}

var shared struct {
	sync.Mutex
	c *client
}

func newClient(t *testing.T) *client {
	t.Helper()
	shared.Lock()
	defer shared.Unlock()
	if shared.c == nil {
		shared.c = connect(t)
	}
	return shared.c
}

func connect(t *testing.T) *client {
	t.Helper()
	base := strings.TrimRight(os.Getenv("POPCAN_E2E_URL"), "/")
	if base == "" {
		base = "http://127.0.0.1:8080"
	}
	jar, _ := cookiejar.New(nil)
	c := &client{base: base, http: &http.Client{Jar: jar, Timeout: 2 * time.Minute}, token: os.Getenv("POPCAN_E2E_TOKEN")}
	if c.token != "" {
		return c
	}
	link := os.Getenv("POPCAN_E2E_SETUP")
	_, secret, ok := strings.Cut(link, "#")
	if !ok || secret == "" {
		t.Fatal("set POPCAN_E2E_SETUP to the setup link the server printed, or POPCAN_E2E_TOKEN to an API token")
	}
	pw := make([]byte, 24)
	_, _ = rand.Read(pw)
	if err := c.do(t.Context(), http.MethodPost, "/api/v1/session/setup", map[string]string{"token": secret, "name": "E2E Owner", "password": hex.EncodeToString(pw)}, nil); err != nil {
		t.Fatalf("setup: %v", err)
	}
	var tok struct {
		Token string `json:"token"`
	}
	scopes := []string{"devices.read", "devices.write"}
	if err := c.do(t.Context(), http.MethodPost, "/api/v1/tokens", map[string]any{"name": "e2e", "scopes": scopes, "days": 1, "mode": "dev"}, &tok); err != nil {
		t.Fatalf("token: %v", err)
	}
	c.token = tok.Token
	t.Logf("API token created; reuse it with POPCAN_E2E_TOKEN to run again")
	return c
}

func (c *client) request(ctx context.Context, method, path string, body any) (*http.Request, error) {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, r)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	} else {
		req.Header.Set("X-Popcan", "1")
	}
	return req, nil
}

func (c *client) do(ctx context.Context, method, path string, body, out any) error {
	req, err := c.request(ctx, method, path, body)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s: %d %s", method, path, resp.StatusCode, bytes.TrimSpace(b[:min(len(b), 300)]))
	}
	if out == nil {
		return nil
	}
	if raw, ok := out.(*[]byte); ok {
		*raw = b
		return nil
	}
	return json.Unmarshal(b, out)
}

func (c *client) wsURL(path string) string {
	u, _ := url.Parse(c.base + path)
	u.Scheme = map[string]string{"https": "wss"}[u.Scheme]
	if u.Scheme == "" {
		u.Scheme = "ws"
	}
	return u.String()
}

type device struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Ready bool   `json:"ready"`
}

func (c *client) waitDevice(t *testing.T, ready func(device) bool, limit time.Duration) device {
	t.Helper()
	deadline := time.Now().Add(limit)
	var d device
	for time.Now().Before(deadline) {
		if err := c.do(t.Context(), http.MethodGet, "/api/v1/device", nil, &d); err != nil {
			t.Logf("get device: %v", err)
		} else if ready(d) {
			return d
		}
		time.Sleep(3 * time.Second)
	}
	t.Fatalf("device not ready after %s (state %q, ready %v)", limit, d.State, d.Ready)
	return d
}

func (c *client) runningDevice(t *testing.T) {
	t.Helper()
	var d device
	if err := c.do(t.Context(), http.MethodGet, "/api/v1/device", nil, &d); err != nil {
		t.Fatalf("get device: %v", err)
	}
	if d.State != "running" {
		owner := &client{base: c.base, http: c.http}
		if err := owner.do(t.Context(), http.MethodPost, "/api/v1/device/start", nil, &d); err != nil {
			t.Fatalf("start device, which only the owner's session may do: %v", err)
		}
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			if err := owner.do(ctx, http.MethodPost, "/api/v1/device/stop", nil, nil); err != nil {
				t.Logf("the phone is left running, only the owner's session stops it: %v", err)
			}
		})
	}
	c.waitDevice(t, func(d device) bool { return d.State == "running" && d.Ready }, 15*time.Minute)
}
