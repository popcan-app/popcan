package admin

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/auth"
	"github.com/popcan-app/popcan/internal/doctor"
)

type probe map[string]string

func (p probe) Exists(path string) bool { _, ok := p[path]; return ok }
func (p probe) Dial(string) error       { return nil }
func (p probe) LacksInit(string) bool   { return false }

func (p probe) ReadFile(path string) ([]byte, error) {
	if v, ok := p[path]; ok {
		return []byte(v), nil
	}
	return nil, os.ErrNotExist
}

type signIns struct{ at time.Time }

func (s *signIns) SignedInAt(context.Context, string) (time.Time, error) { return s.at, nil }

func env(t *testing.T) (*apitest.Env, *Service, *signIns, time.Time) {
	e := apitest.New(t)
	now := time.Now()
	svc := New(Options{DB: e.Store.DB, Q: e.Store.Q, DataDir: t.TempDir(), Version: "test", Now: func() time.Time { return now }, Probe: probe{"/proc/devices": "Character devices:\n511 binder\n"}, Secrets: []string{"agent.apiKey"}})
	si := &signIns{at: now}
	Register(e.API, svc, si, func(context.Context) time.Duration { return 10 * time.Minute })
	e.Start()
	return e, svc, si, now
}

func TestSessions(t *testing.T) {
	e, _, _, _ := env(t)
	ctx := context.Background()
	owner := e.Owner()
	other, err := e.Auth.Login(ctx, "", "correct horse battery", "Browser on a laptop")
	if err != nil {
		t.Fatal(err)
	}
	code, body := e.Do(http.MethodGet, "/api/v1/sessions", "")
	var list []AdminSession
	_ = json.Unmarshal([]byte(body), &list)
	if code != 200 || len(list) != 2 || !list[0].Current || list[1].Current || list[1].UserAgent != "Browser on a laptop" {
		t.Fatalf("%d %s", code, body)
	}
	if strings.Contains(body, auth.HashToken(owner)) || strings.Contains(body, owner) {
		t.Fatal("token or full hash leaked")
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/sessions/"+list[0].ID, ""); c != 409 {
		t.Fatalf("revoked current: %d", c)
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/sessions/0000000000000000", ""); c != 404 {
		t.Fatalf("unknown: %d", c)
	}
	if c, _ := e.Do(http.MethodDelete, "/api/v1/sessions/"+list[1].ID, ""); c != 204 && c != 200 {
		t.Fatalf("revoke: %d", c)
	}
	if _, err := e.Auth.Authenticate(ctx, other); err == nil {
		t.Fatal("revoked session still works")
	}
	_, _ = e.Auth.Login(ctx, "", "correct horse battery", "a")
	_, _ = e.Auth.Login(ctx, "", "correct horse battery", "b")
	if c, b := e.Do(http.MethodDelete, "/api/v1/sessions", ""); c != 200 || !strings.Contains(b, `"revoked":2`) {
		t.Fatalf("others: %d %s", c, b)
	}
	if _, err := e.Auth.Authenticate(ctx, owner); err != nil {
		t.Fatal("current session ended")
	}
}

func TestTokensAndOwnerOnly(t *testing.T) {
	e, _, _, _ := env(t)
	e.Owner()
	ctx := context.Background()
	id, tok, _ := e.Auth.CreateAPIToken(ctx, "home-automation", []string{"widgets.read", "backups.read"})
	_ = e.Auth.RevokeAPIToken(ctx, id)
	_, tok2, _ := e.Auth.CreateAPIToken(ctx, "agent", []string{"*"})
	code, body := e.Do(http.MethodGet, "/api/v1/tokens", "")
	if code != 200 || strings.Contains(body, tok) || !strings.Contains(body, `"scopes":["backups.read","widgets.read"]`) || !strings.Contains(body, `"revoked":`) {
		t.Fatalf("%d %s", code, body)
	}
	e.Token = tok2
	for _, r := range [][2]string{{http.MethodGet, "/api/v1/tokens"}, {http.MethodGet, "/api/v1/sessions"}, {http.MethodDelete, "/api/v1/sessions"}, {http.MethodGet, "/api/v1/system/export"}, {http.MethodPost, "/api/v1/system/reset"}} {
		body := ""
		if r[0] == http.MethodPost {
			body = `{"confirm":"reset"}`
		}
		if c, _ := e.Do(r[0], r[1], body); c != 403 {
			t.Fatalf("token %s %s: %d", r[0], r[1], c)
		}
	}
	if c, b := e.Do(http.MethodGet, "/api/v1/system/about", ""); c != 200 || !strings.Contains(b, `"version":"test"`) {
		t.Fatalf("about %d %s", c, b)
	}
}

type scarce struct{ doctor.Probe }

func (scarce) ReadFile(string) ([]byte, error) {
	return []byte("MemTotal: 8388608 kB\nMemAvailable: 307200 kB\n"), nil
}

func TestDoctor(t *testing.T) {
	e, svc, _, _ := env(t)
	e.Owner()
	code, body := e.Do(http.MethodGet, "/api/v1/system/doctor", "")
	if code != 200 || !strings.Contains(body, `"id":"binder","status":"ok"`) {
		t.Fatalf("%d %s", code, body)
	}
	svc.probe = scarce{svc.probe}
	if got := svc.Doctor(t.Context()); !slices.ContainsFunc(got, func(c AdminCheck) bool { return c.ID == "memory" && c.Short && c.FreeMiB == 300 }) {
		t.Fatalf("%+v", got)
	}
	svc.probe = nil
	if len(svc.Doctor(t.Context())) != 0 {
		t.Fatal("nil probe")
	}
	why := doctor.Result{ID: "phone", Status: doctor.Fail, Detail: "the phone does not start"}
	svc.phones = []func(context.Context) doctor.Result{nil, func(context.Context) doctor.Result { return why }}
	if got := svc.Doctor(t.Context()); len(got) != 1 || got[0] != (AdminCheck{ID: "phone", Status: "fail", Detail: why.Detail}) {
		t.Fatalf("%+v", got)
	}
	why.Detail = ""
	if len(svc.Doctor(t.Context())) != 0 {
		t.Fatal("a phone that is up is listed")
	}
	_ = doctor.OK
}

func untar(t *testing.T, b []byte) map[string][]byte {
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	out := map[string][]byte{}
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		out[h.Name], _ = io.ReadAll(tr)
	}
}

func TestExportHasNoSecrets(t *testing.T) {
	e, svc, si, now := env(t)
	ctx := context.Background()
	e.Owner()
	if _, err := e.Store.DB.ExecContext(ctx, "INSERT INTO settings (key, value, updated_at) VALUES ('agent.apiKey', 'sk-test-secret-value', 1), ('server.name', 'Lab', 1)"); err != nil {
		t.Fatal(err)
	}
	_, tok, _ := e.Auth.CreateAPIToken(ctx, "t", []string{"*"})
	code, body := e.Do(http.MethodGet, "/api/v1/system/export", "")
	if code != 200 {
		t.Fatalf("%d", code)
	}
	files := untar(t, []byte(body))
	if _, ok := files["manifest.json"]; !ok {
		t.Fatal("no manifest")
	}
	dbBytes := files["popcan.db"]
	if bytes.Contains(dbBytes, []byte("sk-test-secret-value")) || bytes.Contains(dbBytes, []byte(auth.HashToken(tok))) || bytes.Contains(dbBytes, []byte(auth.HashToken(e.Token))) || bytes.Contains(dbBytes, []byte("$argon2")) {
		t.Fatal("secret in export")
	}
	p := filepath.Join(t.TempDir(), "x.db")
	_ = os.WriteFile(p, dbBytes, 0o600)
	x, _ := sql.Open("sqlite", "file:"+p)
	defer x.Close()
	var name string
	if err := x.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'server.name'").Scan(&name); err != nil || name != "Lab" {
		t.Fatalf("export lost data: %q %v", name, err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		entries, _ := os.ReadDir(svc.data)
		if len(entries) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("temp files left: %v", entries)
		}
	}
	si.at = now.Add(-time.Hour)
	if c, _ := e.Do(http.MethodGet, "/api/v1/system/export", ""); c != http.StatusPreconditionRequired {
		t.Fatalf("stale export %d", c)
	}
}

func TestExportHoldsNoPostOfSomebodyElse(t *testing.T) {
	t.Parallel()
	e, svc, _, _ := env(t)
	if _, err := e.Store.DB.ExecContext(t.Context(), `INSERT INTO server_apps (id, title, state, since, created_at) VALUES ('notes', 'Notes', 'running', 1, 1);
		INSERT INTO app_posts (id, app, kind, person, address, title, code, link, hash, at) VALUES
		('a', 'notes', 'mail', '', '', 'for-the-owner', 'owners-code', 'https://notes.example.com/owners-link', 'h', 1),
		('b', 'notes', 'mail', 'ben', '', 'for-ben', 'bens-code', 'https://notes.example.com/bens-link', 'h', 1),
		('c', 'notes', 'mail', '?', 'martin@example.com', 'for-martin', '', '', 'h', 1)`); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := svc.Export(t.Context(), &out); err != nil {
		t.Fatal(err)
	}
	b := untar(t, out.Bytes())["popcan.db"]
	if !bytes.Contains(b, []byte("for-the-owner")) {
		t.Error("the owner's own is gone")
	}
	for _, word := range []string{"owners-code", "owners-link", "for-ben", "bens-", "martin"} {
		if bytes.Contains(b, []byte(word)) {
			t.Errorf("the export has %s", word)
		}
	}
}

func TestExportHoldsNoBackupKey(t *testing.T) {
	_, svc, _, _ := env(t)
	dir := filepath.Join(svc.data, "backup-keys")
	if err := errors.Join(os.Mkdir(dir, 0o700), os.WriteFile(filepath.Join(dir, "key.json"), []byte("PCBK2-EXAMPLE"), 0o600)); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := svc.Export(t.Context(), &out); err != nil {
		t.Fatal(err)
	}
	files := untar(t, out.Bytes())
	if len(files) != 2 || files["popcan.db"] == nil || files["manifest.json"] == nil {
		t.Fatalf("%d files", len(files))
	}
	for name, b := range files {
		if bytes.Contains(b, []byte("PCBK2-")) {
			t.Fatalf("%s holds the backup key", name)
		}
	}
}

func TestAResetThatWasCutOffIsFinishedAtTheNextStart(t *testing.T) {
	t.Parallel()
	e, svc, _, _ := env(t)
	ctx, mark := t.Context(), svc.resetMark()
	e.Owner()
	called, broken := 0, errors.New("cut off")
	svc.OnReset(func(context.Context) error { called++; return broken })
	marked := func() bool { _, err := os.Stat(mark); return err == nil }
	if err := svc.FinishReset(ctx); err != nil || called != 0 {
		t.Fatal(err, called)
	}
	if err := os.WriteFile(mark, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := svc.FinishReset(ctx); err != nil || called != 0 || marked() {
		t.Fatal("a server with an owner is reset", err, called, marked())
	}
	if err := svc.Reset(ctx, ResetPhrase); !errors.Is(err, broken) || !marked() {
		t.Fatal(err, marked())
	}
	broken = nil
	for range 2 {
		if err := svc.FinishReset(ctx); err != nil || called != 2 || marked() {
			t.Fatal(err, called, marked())
		}
	}
}

func TestReset(t *testing.T) {
	e, svc, _, _ := env(t)
	ctx := context.Background()
	e.Owner()
	called := 0
	svc.OnReset(func(context.Context) error { called++; return nil })
	if c, _ := e.Do(http.MethodPost, "/api/v1/system/reset", `{"confirm":"nope"}`); c != 422 {
		t.Fatalf("wrong phrase %d", c)
	}
	svc.MayReset(func(context.Context) error { return api.Coded(http.StatusConflict, "tunnel", "disconnect first") })
	if c, b := e.Do(http.MethodPost, "/api/v1/system/reset", `{"confirm":"reset"}`); c != 409 || !strings.Contains(b, `"code":"tunnel"`) || called != 0 {
		t.Fatalf("a reset that something speaks against: %d %s", c, b)
	}
	if st, err := e.Auth.State(ctx); err != nil || !st.HasOwner {
		t.Fatalf("%+v %v", st, err)
	}
	svc.MayReset(nil)
	if c, b := e.Do(http.MethodPost, "/api/v1/system/reset", `{"confirm":"reset"}`); c != 204 && c != 200 {
		t.Fatalf("reset %d %s", c, b)
	}
	st, err := e.Auth.State(ctx)
	if err != nil || st.HasOwner || called != 1 {
		t.Fatalf("%+v %v %d", st, err, called)
	}
	var n int
	_ = e.Store.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM goose_db_version").Scan(&n)
	if n == 0 {
		t.Fatal("migrations table wiped")
	}
	if c, _ := e.Do(http.MethodGet, "/api/v1/sessions", ""); c != 401 {
		t.Fatalf("old session survived: %d", c)
	}
}

func TestAResetGoesOnWhenTheRequestEnds(t *testing.T) {
	t.Parallel()
	e, svc, _, _ := env(t)
	e.Owner()
	ctx, cancel := context.WithCancel(t.Context())
	svc.ended = func(context.Context) { cancel() }
	called := false
	svc.OnReset(func(ctx context.Context) error { called = true; return ctx.Err() })
	if err := svc.Reset(ctx, ResetPhrase); err != nil || !called {
		t.Fatal(err, called)
	}
}

func TestLookingAtAResetLeavesItsMark(t *testing.T) {
	t.Parallel()
	e, svc, _, _ := env(t)
	e.Owner()
	if err := svc.markReset(); err != nil {
		t.Fatal(err)
	}
	if left, err := ResetUnfinished(t.Context(), svc.q, svc.data); err != nil || left {
		t.Fatal(left, err)
	}
	if _, err := os.Stat(svc.resetMark()); err != nil {
		t.Fatal("a reset about to empty the database lost its mark", err)
	}
}
