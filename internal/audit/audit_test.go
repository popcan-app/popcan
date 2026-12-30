package audit_test

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/audit"
	"github.com/popcan-app/popcan/internal/stats"
)

type keySigner struct{ k ed25519.PrivateKey }

func (s keySigner) PublicKey() ed25519.PublicKey { return s.k.Public().(ed25519.PublicKey) }
func (s keySigner) Sign(m []byte) []byte         { return ed25519.Sign(s.k, m) }

func env(t *testing.T) (*apitest.Env, *audit.Log, *time.Time, keySigner) {
	e := apitest.New(t)
	now := time.Unix(1_800_000_000, 0)
	k := keySigner{ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))}
	l := audit.New(e.Store.Q, func() time.Time { return now }, k)
	audit.Register(e.API, l)
	api.Register(e.API, api.Scoped(huma.Operation{OperationID: "things-delete", Method: http.MethodDelete, Path: "/api/v1/things/{id}"}, "settings.write"),
		func(_ context.Context, in *struct {
			ID string `path:"id"`
		},
		) (*struct{}, error) {
			if in.ID == "missing" {
				return nil, huma.Error404NotFound("no")
			}
			return &struct{}{}, nil
		})
	api.Register(e.API, api.Scoped(huma.Operation{OperationID: "things-get", Method: http.MethodGet, Path: "/api/v1/things/{id}"}, "settings.write"),
		func(_ context.Context, _ *struct {
			ID string `path:"id"`
		},
		) (*struct{}, error) {
			return &struct{}{}, nil
		})
	e.Start()
	e.Owner()
	return e, l, &now, k
}

func TestRecordsMutationsOnly(t *testing.T) {
	e, l, _, _ := env(t)
	e.Do(http.MethodGet, "/api/v1/things/a", "")
	e.Do(http.MethodDelete, "/api/v1/things/abc-1", "")
	e.Do(http.MethodDelete, "/api/v1/things/missing", "")
	e.Do(http.MethodDelete, "/api/v1/things/"+strings.Repeat("x", 300), "")
	e.Do(http.MethodDelete, "/api/v1/things/a%20b%3Cscript%3E", "")
	_, tok, _ := e.Auth.CreateAPIToken(t.Context(), "cli", []string{"*"})
	e.Token = tok
	e.Do(http.MethodDelete, "/api/v1/things/t1", "")
	got, err := l.List(t.Context(), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		actor, target string
		status        int
	}{{"", "t1", 204}, {"owner", "", 204}, {"owner", "", 204}, {"owner", "missing", 404}, {"owner", "abc-1", 204}}
	if len(got) != len(want) {
		t.Fatalf("entries %+v", got)
	}
	for i, w := range want {
		g := got[i]
		if g.Action != "things-delete" || g.Target != w.target || g.Status != w.status || (w.actor != "" && g.Actor != w.actor) {
			t.Errorf("%d: %+v", i, g)
		}
	}
	if !strings.HasPrefix(got[0].Actor, "token:tok_") {
		t.Fatalf("token actor %q", got[0].Actor)
	}
}

func TestListAPIOwnerOnly(t *testing.T) {
	e, _, _, _ := env(t)
	e.Do(http.MethodDelete, "/api/v1/things/a", "")
	code, body := e.Do(http.MethodGet, "/api/v1/audit?limit=1", "")
	var page audit.AuditPage
	if code != 200 || json.Unmarshal([]byte(body), &page) != nil || page.Total != 1 || len(page.Entries) != 1 || page.KeepDays != 365 {
		t.Fatalf("%d %s", code, body)
	}
	_, tok, _ := e.Auth.CreateAPIToken(t.Context(), "cli", []string{"*"})
	e.Token = tok
	for _, p := range []string{"/api/v1/audit", "/api/v1/audit/export"} {
		if code, _ := e.Do(http.MethodGet, p, ""); code != http.StatusForbidden {
			t.Fatalf("%s token: %d", p, code)
		}
	}
	e.Token = ""
	if code, _ := e.Do(http.MethodGet, "/api/v1/audit", ""); code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", code)
	}
}

func TestExportSigned(t *testing.T) {
	e, l, _, k := env(t)
	for range 3 {
		e.Do(http.MethodDelete, "/api/v1/things/a", "")
	}
	var b strings.Builder
	if err := l.Export(t.Context(), &b); err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(strings.NewReader(b.String()))
	var lines []string
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	if len(lines) != 4 {
		t.Fatalf("lines %d", len(lines))
	}
	var tr struct{ Trailer audit.AuditTrailer }
	if err := json.Unmarshal([]byte(lines[3]), &tr); err != nil || tr.Trailer.Entries != 3 {
		t.Fatalf("trailer %v %+v", err, tr)
	}
	if !verify(k.PublicKey(), tr.Trailer) {
		t.Fatal("signature does not verify")
	}
	forged := tr.Trailer
	forged.SHA256 = strings.Repeat("0", 64)
	if verify(k.PublicKey(), forged) {
		t.Fatal("forged digest verifies")
	}
	other := ed25519.NewKeyFromSeed([]byte(strings.Repeat("k", 32)))
	if verify(other.Public().(ed25519.PublicKey), tr.Trailer) {
		t.Fatal("wrong key verifies")
	}
}

func TestPrune(t *testing.T) {
	e, l, now, _ := env(t)
	e.Do(http.MethodDelete, "/api/v1/things/a", "")
	*now = now.Add(audit.KeepFor + time.Hour)
	e.Do(http.MethodDelete, "/api/v1/things/b", "")
	if n, err := l.Prune(t.Context()); err != nil || n != 1 {
		t.Fatalf("pruned %d %v", n, err)
	}
	if _, err := l.List(t.Context(), -1, 0); err == nil {
		t.Fatal("negative cursor")
	}
}

func verify(pub ed25519.PublicKey, t audit.AuditTrailer) bool {
	sum, err := hex.DecodeString(t.SHA256)
	if err != nil {
		return false
	}
	sig, err := base64.RawURLEncoding.DecodeString(t.Signature)
	if err != nil {
		return false
	}
	return ed25519.Verify(pub, sum, sig)
}

func TestOpeningASectionIsNoActivity(t *testing.T) {
	e := apitest.New(t)
	l := audit.New(e.Store.Q, time.Now, keySigner{ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))})
	audit.Register(e.API, l)
	stats.Register(e.API, nil, api.OwnerOnly)
	e.Start()
	e.Owner()
	if code, body := e.Do(http.MethodPost, "/api/v1/stats/opened", `{"section":"wallet","wide":true}`); code != http.StatusNoContent {
		t.Fatalf("%d %s", code, body)
	}
	if got, err := l.List(t.Context(), 0, 0); err != nil || len(got) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
}
