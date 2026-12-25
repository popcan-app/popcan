package aliases

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/aliases/aliasestest"
	"github.com/popcan-app/popcan/internal/api/apitest"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/secrets/memory"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

var keys = map[string]string{SimpleLogin: aliasestest.SimpleLoginKey, Addy: aliasestest.AddyKey}

type rig struct {
	*Service
	cloud *aliasestest.Cloud
	sec   secrets.Store
	log   *bytes.Buffer
}

func newRig(t *testing.T) rig {
	t.Helper()
	cloud, sec, log := aliasestest.New(t), memory.New(), &bytes.Buffer{}
	st, err := store.Open(t.Context(), storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return rig{New(Deps{
		Q: st.Q, Secrets: sec, Now: time.Now, HTTP: cloud.Client(),
		Log: slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug})),
	}), cloud, sec, log}
}

func each(t *testing.T, f func(t *testing.T, r rig, name string)) {
	for name, key := range keys {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			if err := r.Connect(t.Context(), name, " "+key+"\n"); err != nil {
				t.Fatal(err)
			}
			f(t, r, name)
			if strings.Contains(r.log.String(), key) {
				t.Fatal("the key is in the log")
			}
		})
	}
}

func TestAnAliasIsFoundBeforeOneIsMade(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, r rig, _ string) {
		ctx := t.Context()
		r.cloud.Add(
			aliasestest.Alias{Address: "off@sl.example", Note: "shop.example", Off: true},
			aliasestest.Alias{Address: "near@sl.example", Note: "Used on myshop.example and shop.example.org, ask bill@shop.example"},
			aliasestest.Alias{Address: "Mine@sl.example", Note: "For https://www.shop.example/login."},
		)
		if at, err := r.Find(ctx, "accounts.shop.example", "shop.example"); err != nil || at != "mine@sl.example" {
			t.Fatalf("%q %v", at, err)
		}
		if at, err := r.Find(ctx, "new.example", "new.example"); err != nil || at != "" {
			t.Fatalf("%q %v", at, err)
		}
		at, err := r.Make(ctx, "new.example", "new.example")
		if err != nil || !strings.Contains(at, "@") {
			t.Fatalf("%q %v", at, err)
		}
		all := r.cloud.Aliases()
		if got := all[len(all)-1]; got.Address != at || got.Note != "Made by Popcan for new.example" {
			t.Fatalf("%+v", got)
		}
		if again, err := r.Find(ctx, "new.example", "new.example"); err != nil || again != at {
			t.Fatalf("%q %v", again, err)
		}
		r.cloud.Break(http.StatusInternalServerError)
		if again, err := r.Find(ctx, "new.example", "new.example"); err != nil || again != at {
			t.Fatalf("while the service is away: %q %v", again, err)
		}
		r.cloud.Break(0)
		r.cloud.TurnOff(at)
		if again, err := r.Find(ctx, "new.example", "new.example"); err != nil || again != "" {
			t.Fatalf("one that is off: %q %v", again, err)
		}
	})
}

func TestAnAliasUsedOnAHostIsFound(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	if err := r.Connect(t.Context(), SimpleLogin, keys[SimpleLogin]); err != nil {
		t.Fatal(err)
	}
	r.cloud.Add(aliasestest.Alias{Address: "used@sl.example", Used: "www.shop.example"}, aliasestest.Alias{Address: "gone@sl.example", Used: "old.example", Off: true})
	for host, want := range map[string]string{"www.shop.example": "used@sl.example", "old.example": ""} {
		if at, err := r.Find(t.Context(), host, strings.TrimPrefix(host, "www.")); err != nil || at != want {
			t.Fatalf("%s: %q %v", host, at, err)
		}
	}
}

func TestTheOwnersDomain(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, r rig, name string) {
		ctx := t.Context()
		list, err := r.Domains(ctx)
		if err != nil || !slices.Contains(list, Domain{Name: "own.example", Own: true}) || !slices.ContainsFunc(list, func(d Domain) bool { return !d.Own }) {
			t.Fatalf("%+v %v", list, err)
		}
		if err := r.SetDomain(ctx, "elsewhere.example"); !errors.Is(err, ErrDomain) {
			t.Fatal(err)
		}
		if err := r.SetDomain(ctx, "own.example"); err != nil {
			t.Fatal(err)
		}
		at, err := r.Make(ctx, "www.green-leaf.example", "green-leaf.example")
		if err != nil || !strings.HasSuffix(at, "@own.example") || name == SimpleLogin && at != "green-leaf.dog@own.example" {
			t.Fatalf("%q %v", at, err)
		}
		if err := r.Connect(ctx, name, keys[name]); err != nil {
			t.Fatal(err)
		}
		if st, _ := r.Status(ctx); st.Domain != "own.example" {
			t.Fatalf("a new key of the same service forgets the domain: %+v", st)
		}
	})
}

func TestSitesOfOneNameGetTheirOwnAliases(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	ctx := t.Context()
	r.cloud.Plain()
	if err := r.Connect(ctx, SimpleLogin, keys[SimpleLogin]); err != nil {
		t.Fatal(err)
	}
	if err := r.SetDomain(ctx, "own.example"); err != nil {
		t.Fatal(err)
	}
	var made []string
	for _, site := range []string{"shop.example", "shop.example.org", "shop.example"} {
		at, err := r.Make(ctx, site, site)
		if err != nil || !strings.HasPrefix(at, "shop-") && !strings.HasPrefix(at, "example-") || slices.Contains(made, at) {
			t.Fatalf("%s: %q %v", site, at, err)
		}
		made = append(made, at)
	}
}

func TestARefusalIsSaidInPopcansWords(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, r rig, _ string) {
		ctx := t.Context()
		r.cloud.Fill(true)
		if at, err := r.Make(ctx, "a.example", "a.example"); !errors.Is(err, ErrLimit) || at != "" {
			t.Fatalf("%q %v", at, err)
		}
		r.cloud.Fill(false)
		for status, want := range map[int]error{301: ErrService, 401: ErrKey, 403: ErrRefused, 422: ErrRefused, 429: ErrLimit, 500: ErrUnreachable, 503: ErrUnreachable} {
			r.cloud.Break(status)
			if at, err := r.Find(ctx, "a.example", "a.example"); !errors.Is(err, want) || at != "" {
				t.Fatalf("%d: %q %v", status, at, err)
			}
			if at, err := r.Make(ctx, "a.example", "a.example"); !errors.Is(err, want) || at != "" {
				t.Fatalf("%d: %q %v", status, at, err)
			}
		}
	})
}

func TestTheKey(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	ctx := t.Context()
	if _, err := r.Find(ctx, "a.example", "a.example"); !errors.Is(err, ErrNone) {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "short", "wrong-key-for-the-tests", "with space-in-the-key", "with\r\nX-Header: line"} {
		if err := r.Connect(ctx, SimpleLogin, bad); !errors.Is(err, ErrKey) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	if err := r.Connect(ctx, "elsewhere", keys[Addy]); !errors.Is(err, ErrUnknown) {
		t.Fatal(err)
	}
	if st, err := r.Status(ctx); err != nil || st != (Status{Service: None}) {
		t.Fatalf("%+v %v", st, err)
	}
	if err := r.Connect(ctx, SimpleLogin, keys[SimpleLogin]); err != nil {
		t.Fatal(err)
	}
	first, _ := r.d.Q.AliasServiceGet(ctx)
	at, err := r.Make(ctx, "a.example", "a.example")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Connect(ctx, Addy, keys[Addy]); err != nil {
		t.Fatal(err)
	}
	if _, err := r.sec.Value(ctx, first.Secret, "t"); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("the key of the service before is kept: %v", err)
	}
	second, _ := r.d.Q.AliasServiceGet(ctx)
	if err := r.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := r.sec.Value(ctx, second.Secret, "t"); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("the key is kept: %v", err)
	}
	if again, err := r.Find(ctx, "a.example", "a.example"); err != nil || again != at {
		t.Fatalf("an alias made before is forgotten: %q %v", again, err)
	}
}

func TestLabel(t *testing.T) {
	t.Parallel()
	for site, want := range map[string]string{
		"shop.example": "shop", "parcelo.co.uk": "parcelo", "green-leaf.example": "green-leaf", "xn--e1afmkfd.xn--p1ai": "xn-e1afmkfd",
		strings.Repeat("a", 60) + ".example": strings.Repeat("a", 20), "192.0.2.1": "192-0-2-1",
	} {
		if got := label(site); got != want {
			t.Errorf("%s: %q", site, got)
		}
	}
}

func TestOnlyTheOwner(t *testing.T) {
	t.Parallel()
	e := apitest.New(t)
	cloud := aliasestest.New(t)
	svc := New(Deps{Q: e.Store.Q, Secrets: memory.New(), Now: time.Now, HTTP: cloud.Client(), Log: slog.New(slog.DiscardHandler)})
	late := errors.New("sign in again")
	var recent error
	Register(e.API, svc, func(context.Context) error { return recent })
	e.Start()
	e.Owner()
	owner := e.Token
	recent = late
	body := `{"service":"addy","key":"` + aliasestest.AddyKey + `"}`
	if code, _ := e.Do(http.MethodPost, "/api/v1/aliases/connect", body); code < 400 || len(cloud.Calls()) != 0 {
		t.Fatal(code)
	}
	recent = nil
	code, got := e.Do(http.MethodPost, "/api/v1/aliases/connect", body)
	if code != http.StatusOK || strings.Contains(got, aliasestest.AddyKey) {
		t.Fatal(code, got)
	}
	cloud.Break(http.StatusUnauthorized)
	if code, got := e.Do(http.MethodGet, "/api/v1/aliases/domains", ""); code != http.StatusUnprocessableEntity || !strings.Contains(got, `"key"`) || strings.Contains(got, aliasestest.AddyKey) {
		t.Fatal(code, got)
	}
	_, tok, err := e.Auth.CreateAPIToken(t.Context(), "all", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	e.Token = tok
	for _, x := range [][2]string{{http.MethodGet, ""}, {http.MethodGet, "/domains"}, {http.MethodPost, "/disconnect"}} {
		if code, _ := e.Do(x[0], "/api/v1/aliases"+x[1], ""); code != http.StatusForbidden {
			t.Fatalf("a token at %v: %d", x, code)
		}
	}
	e.Token = owner
	if code, got := e.Do(http.MethodPost, "/api/v1/aliases/disconnect", ""); code != http.StatusOK || !strings.Contains(got, `"none"`) {
		t.Fatal(code, got)
	}
}

func TestTheLastRefusalIsKeptUntilItWorksAgain(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, r rig, _ string) {
		ctx := t.Context()
		want := func(problem string) {
			t.Helper()
			if st, err := r.Status(ctx); err != nil || st.Problem != problem || (st.ProblemAt != 0) != (problem != "") {
				t.Fatalf("want %q: %+v %v", problem, st, err)
			}
		}
		want("")
		r.cloud.Break(http.StatusTooManyRequests)
		if _, err := r.Make(ctx, "a.example", "a.example"); !errors.Is(err, ErrLimit) {
			t.Fatal(err)
		}
		want("limit")
		r.cloud.Break(0)
		if _, err := r.Domains(ctx); err != nil {
			t.Fatal(err)
		}
		want("limit")
		if _, err := r.Make(ctx, "a.example", "a.example"); err != nil {
			t.Fatal(err)
		}
		want("")
		r.cloud.Break(http.StatusUnauthorized)
		if _, err := r.Domains(ctx); !errors.Is(err, ErrKey) {
			t.Fatal(err)
		}
		want("key")
		r.cloud.Break(0)
		if _, err := r.Domains(ctx); err != nil {
			t.Fatal(err)
		}
		want("")
		gone, cancel := context.WithCancel(ctx)
		cancel()
		_, _ = r.Make(gone, "b.example", "b.example")
		want("")
	})
}

func TestAnotherDomainSettlesARefusalOfTheDomain(t *testing.T) {
	t.Parallel()
	each(t, func(t *testing.T, r rig, _ string) {
		ctx := t.Context()
		for problem, want := range map[string]string{"domain": "", "limit": "limit"} {
			if err := r.d.Q.AliasServiceProblem(ctx, db.AliasServiceProblemParams{Problem: problem, ProblemAt: 5}); err != nil {
				t.Fatal(err)
			}
			if err := r.SetDomain(ctx, "own.example"); err != nil {
				t.Fatal(err)
			}
			if st, err := r.Status(ctx); err != nil || st.Problem != want || (st.ProblemAt != 0) != (want != "") {
				t.Fatalf("%s: %+v %v", problem, st, err)
			}
		}
	})
}
