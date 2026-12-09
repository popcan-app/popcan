package peersapi_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/contracts/id"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/api/peersapi"
	"github.com/popcan-app/popcan/internal/peers"
)

var stale atomic.Bool

func window(context.Context) time.Duration {
	if stale.Load() {
		return 0
	}
	return time.Hour
}

func env(t *testing.T, name string) (*apitest.Env, *peers.Service) {
	t.Helper()
	e := apitest.New(t)
	p, err := peers.New(context.Background(), e.Store.Q, peers.Options{
		Name:   func(context.Context) string { return name },
		Listen: func(context.Context) string { return "127.0.0.1:0" },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	peersapi.Register(e.API, p, peersapi.Auth{SignIns: e.Auth, Window: window})
	e.Start()
	e.Owner()
	return e, p
}

func TestSelfShowsThePublicKey(t *testing.T) {
	e, p := env(t, "Home")
	c, b := e.Do(http.MethodGet, "/api/v1/servers", "")
	if c != 200 {
		t.Fatalf("%d %s", c, b)
	}
	var self peersapi.Self
	if err := json.Unmarshal([]byte(b), &self); err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(self.PublicKey)
	if err != nil || !bytes.Equal(raw, p.PublicKey()) {
		t.Fatalf("public key %q", self.PublicKey)
	}
	fromID, err := id.DecodeID(self.ID)
	if err != nil || !bytes.Equal(fromID, raw) {
		t.Fatalf("id %q does not carry the key", self.ID)
	}
	if self.Short != id.Short(self.ID) || len(self.Short) >= len(self.ID) {
		t.Fatalf("short %q", self.Short)
	}
	if f := leakedKey(b, p.EndpointKey()); f != "" {
		t.Fatalf("the private key left the server as %q", f)
	}
}

func leakedKey(body string, key ed25519.PrivateKey) string {
	body = strings.ToLower(body)
	for _, secret := range [][]byte{key, key.Seed()} {
		forms := []string{
			string(secret),
			hex.EncodeToString(secret),
			base64.StdEncoding.EncodeToString(secret),
			base64.RawStdEncoding.EncodeToString(secret),
			base64.URLEncoding.EncodeToString(secret),
			base64.RawURLEncoding.EncodeToString(secret),
		}
		for _, f := range forms {
			if strings.Contains(body, strings.ToLower(f)) {
				return f
			}
		}
	}
	return ""
}

func TestLeakedKeyCatchesTheSeed(t *testing.T) {
	_, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	seed := key.Seed()
	for _, leak := range []string{
		hex.EncodeToString(seed),
		strings.ToUpper(hex.EncodeToString(seed)),
		base64.RawURLEncoding.EncodeToString(seed),
		base64.StdEncoding.EncodeToString(key),
		`{"x":"` + base64.RawStdEncoding.EncodeToString(seed) + `"}`,
	} {
		if leakedKey(leak, key) == "" {
			t.Fatalf("leak %q not caught", leak)
		}
	}
	if f := leakedKey(base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)), key); f != "" {
		t.Fatalf("the public key flagged as %q", f)
	}
}

func poll(t *testing.T, f func() bool) {
	t.Helper()
	for range 500 {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out")
}

func TestJoinOverAPI(t *testing.T) {
	me, mp := env(t, "Home")
	je, _ := env(t, "Office")
	c, b := me.Do(http.MethodPost, "/api/v1/servers/tokens", "")
	if c != 200 {
		t.Fatalf("%d %s", c, b)
	}
	var tok peers.Token
	_ = json.Unmarshal([]byte(b), &tok)
	body, _ := json.Marshal(map[string]string{"token": tok.Text, "address": mp.Addr().String()})
	c, b = je.Do(http.MethodPost, "/api/v1/servers/join", string(body))
	if c != 200 {
		t.Fatalf("join %d %s", c, b)
	}
	var at peers.Attempt
	_ = json.Unmarshal([]byte(b), &at)
	var pend []peers.Pending
	poll(t, func() bool {
		_, b := me.Do(http.MethodGet, "/api/v1/servers/pending", "")
		_ = json.Unmarshal([]byte(b), &pend)
		return len(pend) == 1
	})
	if c, _ := me.Do(http.MethodPost, "/api/v1/servers/pending/"+pend[0].ID, `{"accept":true}`); c != 409 {
		t.Fatalf("accepted without the codes: %d", c)
	}
	if c, _ := me.Do(http.MethodPost, "/api/v1/servers/pending/"+pend[0].ID, `{"accept":true,"fingerprint":"`+pend[0].Fingerprint+`"}`); c != 204 {
		t.Fatalf("decide %d", c)
	}
	poll(t, func() bool {
		_, b := je.Do(http.MethodGet, "/api/v1/servers/join/"+at.ID, "")
		return strings.Contains(b, `"joined"`)
	})
	if _, b := me.Do(http.MethodGet, "/api/v1/servers", ""); !strings.Contains(b, `"member"`) {
		t.Fatal(b)
	}
	if c, _ := je.Do(http.MethodPost, "/api/v1/servers/join", `{"token":"nope"}`); c != 422 {
		t.Fatalf("bad token %d", c)
	}
	if c, _ := me.Do(http.MethodDelete, "/api/v1/servers/tokens/00", ""); c != 404 {
		t.Fatalf("used token revoke %d", c)
	}
	if c, _ := me.Do(http.MethodPost, "/api/v1/servers/pending/abc", `{"accept":true}`); c != 404 {
		t.Fatalf("unknown pending %d", c)
	}
	if c, _ := me.Do(http.MethodDelete, "/api/v1/servers/pop1nope", ""); c != 404 {
		t.Fatalf("unknown server %d", c)
	}
	if c, _ := je.Do(http.MethodGet, "/api/v1/servers/join/abc", ""); c != 404 {
		t.Fatalf("unknown attempt %d", c)
	}
}

func TestJoinNeedsTheOwnersRecentSignIn(t *testing.T) {
	me, mp := env(t, "Home")
	c, b := me.Do(http.MethodPost, "/api/v1/servers/tokens", "")
	if c != 200 {
		t.Fatalf("%d %s", c, b)
	}
	var tok peers.Token
	_ = json.Unmarshal([]byte(b), &tok)
	join, _ := json.Marshal(map[string]string{"token": tok.Text, "address": mp.Addr().String()})
	ops := []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/servers/tokens", ""},
		{http.MethodPost, "/api/v1/servers/join", string(join)},
		{http.MethodPost, "/api/v1/servers/pending/abc", `{"accept":true,"fingerprint":"x"}`},
	}
	owner := me.Token
	_, scoped, err := me.Auth.CreateAPIToken(t.Context(), "agent", []string{"servers.write", "servers.read"})
	if err != nil {
		t.Fatal(err)
	}
	me.Token = scoped
	for _, op := range ops {
		if c, b := me.Do(op.method, op.path, op.body); c != http.StatusForbidden {
			t.Fatalf("token %s %s: %d %s", op.method, op.path, c, b)
		}
	}
	if c, _ := me.Do(http.MethodGet, "/api/v1/servers", ""); c != 200 {
		t.Fatalf("token list %d", c)
	}
	me.Token = owner
	stale.Store(true)
	defer stale.Store(false)
	for _, op := range ops {
		if c, b := me.Do(op.method, op.path, op.body); c != http.StatusPreconditionRequired {
			t.Fatalf("stale %s %s: %d %s", op.method, op.path, c, b)
		}
	}
	if c, _ := me.Do(http.MethodDelete, "/api/v1/servers/tokens/"+tok.ID, ""); c != 204 {
		t.Fatalf("revoke with a stale session %d", c)
	}
}
