package vault

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/api/apitest"
)

func TestAnExportComesBackTheSame(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s, _, _ := newSvc(t)
	full := addLogin(t, s, StashInput{Name: "Shop, \"big\"", Username: "ada", Email: "ada@example.com", Value: new("p,\"w\n=1"), Seed: new(testSeed), Sites: []string{"shop.example", "http://10.0.0.5:8080"}, Apps: []string{"com.example.shop", "com.example.shop@10"}, Note: "two\nlines"})
	addLogin(t, s, StashInput{Name: "Code only", Username: "ada", Seed: new(otherSeed)})
	gone := addLogin(t, s, StashInput{Name: "Gone", Value: new("gone-secret")})
	if err := s.Delete(ctx, gone.ID, you); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, StashInput{Kind: KindLogin, Name: "Mail", Value: new("own-secret"), Own: true}, you); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreatePasskey(ctx, createReq("example.com", algES256), "", you); err != nil {
		t.Fatal(err)
	}
	x, err := s.Export(ctx, you)
	if err != nil || x.Exported != 2 || x.Passkeys != 1 || x.Failed != 0 || strings.Contains(x.CSV, "gone-secret") || strings.Contains(x.CSV, "own-secret") {
		t.Fatalf("%+v %v", x, err)
	}
	to, _, _ := newSvc(t)
	if r, err := to.Import(ctx, []byte(x.CSV), you); err != nil || r.Imported != 2 || r.Skipped != 0 {
		t.Fatalf("%+v %v", r, err)
	}
	l, err := to.List(ctx, "", "password", "", "", "", 0)
	if err != nil || len(l.Items) != 1 {
		t.Fatalf("%+v %v", l, err)
	}
	got, err := to.Get(ctx, l.Items[0].ID)
	if err != nil || got.Name != full.Name || got.Username != "ada" || got.Email != "ada@example.com" || got.Note != full.Note || !got.Code || got.Access != AccessAsk ||
		!slices.Equal(got.Apps, full.Apps) || !slices.Equal(got.Sites, []string{"10.0.0.5:8080", "shop.example"}) {
		t.Fatalf("%+v %v", got, err)
	}
	if v, err := to.Part(ctx, got.ID, PartPassword); err != nil || v != "p,\"w\n=1" {
		t.Fatalf("%q %v", v, err)
	}
	if l, _ := to.List(ctx, "", "code", "", "", "", 0); len(l.Items) != 2 {
		t.Fatalf("%+v", l)
	}
}

func TestOnlyTheOwnerExports(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	svc := New(e.Store, NewKeyring(KeyPath(t.TempDir())), time.Now, func(string) string { return "" })
	si := &signIns{time.Now()}
	Register(e.API, svc, si, func(context.Context) time.Duration { return time.Minute }, time.Now)
	e.Start()
	e.Owner()
	addLogin(t, svc, StashInput{Name: "A", Value: new("pw-secret")})
	if code, body := e.Do(http.MethodPost, "/api/v1/stash/export", ""); code != http.StatusOK || !strings.Contains(body, "pw-secret") {
		t.Fatal(code, body)
	}
	si.at = time.Now().Add(-time.Hour)
	if code, body := e.Do(http.MethodPost, "/api/v1/stash/export", ""); code != http.StatusPreconditionRequired || strings.Contains(body, "pw-secret") {
		t.Fatal(code, body)
	}
	_, tok, _ := e.Auth.CreateAPIToken(t.Context(), "mcp", []string{"stash.*"})
	e.Token, si.at = tok, time.Now()
	if code, body := e.Do(http.MethodPost, "/api/v1/stash/export", ""); code != http.StatusForbidden || strings.Contains(body, "pw-secret") {
		t.Fatal(code, body)
	}
}
