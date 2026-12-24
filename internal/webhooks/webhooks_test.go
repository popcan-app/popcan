package webhooks_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/webhooks"
)

type sender struct {
	mu  sync.Mutex
	got []webhooks.Delivery
	err map[string]error
}

func (s *sender) Send(_ context.Context, d webhooks.Delivery) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got = append(s.got, d)
	return s.err[d.URL]
}

type env struct {
	api  *apitest.Env
	svc  *webhooks.Service
	send *sender
	now  *time.Time
}

func setup(t *testing.T) env {
	t.Helper()
	e := apitest.New(t)
	now := time.Unix(1_800_000_000, 0)
	s := &sender{err: map[string]error{}}
	return env{api: e, send: s, now: &now, svc: webhooks.New(e.Store.Q, memory.New(), s, func() time.Time { return now })}
}

const hookURL = "https://hooks.example.com/T0/secret-path"

func input() webhooks.Input {
	return webhooks.Input{Name: "Chat", URL: hookURL, Events: []string{webhooks.EventTaskFailed}, Enabled: true}
}

func TestEmitDeliversOnlyWhatWasAskedFor(t *testing.T) {
	e := setup(t)
	ctx := t.Context()
	w, key, err := e.svc.Create(ctx, input())
	if err != nil || w.Host != "hooks.example.com" || !strings.HasPrefix(key, "whsec_") {
		t.Fatal(err, w.Host)
	}
	off := input()
	off.Enabled = false
	if _, _, err := e.svc.Create(ctx, off); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Emit(ctx, webhooks.EventBackupFinished, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Emit(ctx, webhooks.EventTaskFailed, map[string]string{"task": "Daily\u202e\x00" + strings.Repeat("x", 500)}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Emit(ctx, "made.up", nil); !errors.Is(err, webhooks.ErrInvalid) {
		t.Fatal(err)
	}
	_ = e.svc.Tick(ctx)
	_ = e.svc.Tick(ctx)
	if len(e.send.got) != 1 || e.send.got[0].URL != hookURL || e.send.got[0].Key != key {
		t.Fatalf("%d deliveries", len(e.send.got))
	}
	var p webhooks.Payload
	if err := json.Unmarshal(e.send.got[0].Body, &p); err != nil || p.Version != 1 || p.Event != webhooks.EventTaskFailed || p.ID != e.send.got[0].ID {
		t.Fatalf("%v %+v", err, p)
	}
	if v := p.Data["task"]; len([]rune(v)) > 200 || strings.ContainsAny(v, "\u202e\x00") {
		t.Fatal("data not cleaned")
	}
}

func TestRetriesThenGivesUpWithoutHoldingOthers(t *testing.T) {
	e := setup(t)
	ctx := t.Context()
	bad, _, _ := e.svc.Create(ctx, input())
	good := input()
	good.URL = "http://192.168.1.20:8080/hook"
	ok, _, _ := e.svc.Create(ctx, good)
	e.send.err[hookURL] = errors.New("dial https://hooks.example.com/T0/secret-path: refused")
	_ = e.svc.Emit(ctx, webhooks.EventTaskFailed, nil)
	for _, wait := range []time.Duration{0, 30 * time.Second, 5 * time.Minute, time.Hour, 24 * time.Hour} {
		*e.now = e.now.Add(wait)
		_ = e.svc.Tick(ctx)
	}
	l, _ := e.svc.List(ctx)
	if l[0].ID != bad.ID || l[0].Failures != 1 || l[0].Pending != 0 || l[1].ID != ok.ID || l[1].Failures != 0 || l[1].LastOK == 0 {
		t.Fatalf("%+v", l)
	}
	if len(e.send.got) != 5 {
		t.Fatalf("%d sends, want 4 tries and 1 success", len(e.send.got))
	}
	var leaked int
	_ = e.api.Store.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM webhook_deliveries WHERE error LIKE '%secret-path%'").Scan(&leaked)
	if leaked != 0 {
		t.Fatal("the address reached a stored error")
	}
	*e.now = e.now.Add(8 * 24 * time.Hour)
	_ = e.svc.Tick(ctx)
	if l, _ := e.svc.List(ctx); l[0].Failures != 0 {
		t.Fatal("old deliveries kept")
	}
}

func TestInputRejectedAndCapped(t *testing.T) {
	e := setup(t)
	ctx := t.Context()
	for _, u := range []string{"", "ftp://example.com", "javascript:alert(1)", "https://user:pw@example.com/", "https://example.com/#x", "https:///x", "https://example.com/a b", "https://example.com/\r\nX: y"} {
		in := input()
		in.URL = u
		if _, _, err := e.svc.Create(ctx, in); !errors.Is(err, webhooks.ErrInvalid) {
			t.Errorf("%q: %v", u, err)
		}
	}
	in := input()
	in.Events = []string{"task.failed", "screen.text"}
	if _, _, err := e.svc.Create(ctx, in); !errors.Is(err, webhooks.ErrInvalid) {
		t.Fatal(err)
	}
	for range webhooks.MaxWebhooks {
		if _, _, err := e.svc.Create(ctx, input()); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := e.svc.Create(ctx, input()); !errors.Is(err, webhooks.ErrLimit) {
		t.Fatal(err)
	}
	var err error
	for range webhooks.MaxPending {
		if err = e.svc.Emit(ctx, webhooks.EventTaskFailed, nil); err != nil {
			break
		}
	}
	n, _ := e.api.Store.Q.CountPendingWebhookDeliveries(ctx)
	if !errors.Is(err, webhooks.ErrLimit) || n != webhooks.MaxPending {
		t.Fatal(err, n)
	}
}

func TestUpdateKeepsTheAddressAndKey(t *testing.T) {
	e := setup(t)
	ctx := t.Context()
	w, key, _ := e.svc.Create(ctx, input())
	in := input()
	in.URL, in.Name = "", "Renamed"
	if got, err := e.svc.Update(ctx, w.ID, in); err != nil || got.Name != "Renamed" || got.Host != w.Host {
		t.Fatal(err, got)
	}
	in.URL = "https://other.example.com/x"
	if got, err := e.svc.Update(ctx, w.ID, in); err != nil || got.Host != "other.example.com" {
		t.Fatal(err, got)
	}
	if err := e.svc.Test(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	if d := e.send.got[0]; d.URL != in.URL || d.Key != key {
		t.Fatal("the new address lost its key")
	}
	_ = e.svc.Emit(ctx, webhooks.EventTaskFailed, nil)
	if err := e.svc.Delete(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	_ = e.svc.Tick(ctx)
	if len(e.send.got) != 1 {
		t.Fatal("a deleted webhook was called")
	}
	if err := e.svc.Delete(ctx, w.ID); !errors.Is(err, webhooks.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestHTTPSignsAndNeverFollows(t *testing.T) {
	var sig, body, id string
	hits := 0
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		b, _ := io.ReadAll(r.Body)
		sig, body, id = r.Header.Get("Popcan-Signature"), string(b), r.Header.Get("Popcan-Event-Id")
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/ok", http.StatusTemporaryRedirect)
		case "/down":
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer target.Close()
	h := webhooks.NewHTTP(func(netip.Addr) bool { return true })
	d := webhooks.Delivery{URL: target.URL + "/ok", Key: "whsec_test", ID: "evt_1", Body: []byte(`{"a":1}`), At: time.Unix(1_800_000_000, 0)}
	if err := h.Send(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	if want := "t=1800000000,v1=" + webhooks.Sign("whsec_test", "evt_1", 1_800_000_000, d.Body); sig != want || body != `{"a":1}` || id != "evt_1" {
		t.Fatal(sig, body, id)
	}
	for _, other := range []string{webhooks.Sign("whsec_other", "evt_1", 1_800_000_000, d.Body), webhooks.Sign("whsec_test", "evt_2", 1_800_000_000, d.Body), webhooks.Sign("whsec_test", "evt_1", 1, d.Body), webhooks.Sign("whsec_test", "evt_1", 1_800_000_000, []byte(`{"a":2}`))} {
		if strings.HasSuffix(sig, other) {
			t.Fatal("signature does not bind key, id, time and body")
		}
	}
	hits = 0
	for _, p := range []string{"/redirect", "/down"} {
		d.URL = target.URL + p
		if err := h.Send(t.Context(), d); !errors.Is(err, webhooks.ErrRefused) {
			t.Fatal(p, err)
		}
	}
	if hits != 2 {
		t.Fatal("a redirect was followed")
	}
	if err := webhooks.NewHTTP(webhooks.AllowedAddr).Send(t.Context(), d); !errors.Is(err, webhooks.ErrAddress) || hits != 2 {
		t.Fatalf("loopback reached: %v", err)
	}
}

func TestAllowedAddr(t *testing.T) {
	for a, want := range map[string]bool{
		"192.168.1.5": true, "10.0.0.1": true, "203.0.113.7": true, "127.0.0.1": false, "::1": false, "::ffff:127.0.0.1": false,
		"169.254.169.254": false, "fe80::1": false, "0.0.0.0": false, "224.0.0.1": false, "255.255.255.255": false,
		"fd00:ec2::254": false, "100.100.100.200": false, "64:ff9b::a9fe:a9fe": false, "64:ff9b::7f00:1": false, "64:ff9b::c0a8:105": true,
	} {
		if webhooks.AllowedAddr(netip.MustParseAddr(a)) != want {
			t.Error(a)
		}
	}
}

func TestAPIIsOwnerOnly(t *testing.T) {
	e := setup(t)
	webhooks.Register(e.api.API, e.svc)
	e.api.Start()
	e.api.Owner()
	body := `{"name":"Chat","url":"` + hookURL + `","events":["task.failed"],"enabled":true}`
	code, out := e.api.Do(http.MethodPost, "/api/v1/webhooks", body)
	var c webhooks.CreatedWebhook
	_ = json.Unmarshal([]byte(out), &c)
	if code != 200 || c.Key == "" || strings.Contains(out, "secret-path") {
		t.Fatal(code, out)
	}
	if code, out := e.api.Do(http.MethodGet, "/api/v1/webhooks", ""); code != 200 || strings.Contains(out, "secret-path") || strings.Contains(out, c.Key) {
		t.Fatal("address or key in the list", code)
	}
	e.send.err[hookURL] = webhooks.ErrRefused
	if code, out := e.api.Do(http.MethodPost, "/api/v1/webhooks/"+c.Webhook.ID+"/test", ""); code != 200 || !strings.Contains(out, `"ok":false`) {
		t.Fatal(code, out)
	}
	_, tok, _ := e.api.Auth.CreateAPIToken(t.Context(), "all", []string{"settings.*"})
	e.api.Token = tok
	for _, r := range [][3]string{{"GET", "", ""}, {"POST", "", body}, {"PUT", "/" + c.Webhook.ID, body}, {"DELETE", "/" + c.Webhook.ID, ""}, {"POST", "/" + c.Webhook.ID + "/test", ""}} {
		if code, _ := e.api.Do(r[0], "/api/v1/webhooks"+r[1], r[2]); code != 403 {
			t.Errorf("%s %s with a token: %d", r[0], r[1], code)
		}
	}
}
