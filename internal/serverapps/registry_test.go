package serverapps_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/db"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestADigestIsAskedFromTheRegistry(t *testing.T) {
	t.Parallel()
	digest := "sha256:" + strings.Repeat("ab", 32)
	realm := "https://auth.example/token?x=1"
	tokens := 0
	g := serverapps.NewRegistryOver(roundTrip(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		switch {
		case r.URL.Host == "auth.example":
			tokens++
			if q := r.URL.Query(); q.Get("scope") != "repository:library/web:pull" || q.Get("service") != "s" || q.Get("x") != "1" || r.Header.Get("Authorization") != "" {
				t.Errorf("token asked with %s", r.URL)
			}
			_, _ = io.WriteString(w, `{"token":"t"}`)
		case r.URL.Host == "registry-1.docker.io" && r.Header.Get("Authorization") == "":
			w.Header().Set("WWW-Authenticate", `Bearer realm="`+realm+`",service="s",scope="other"`)
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/v2/library/web/manifests/1", r.URL.Path == "/v2/open/manifests/2":
			w.Header().Set("Docker-Content-Digest", digest)
		case r.URL.Path == "/v2/odd/manifests/1":
			w.Header().Set("Docker-Content-Digest", "sha256:short")
		case r.URL.Path == "/v2/broken/manifests/1":
			w.WriteHeader(http.StatusBadGateway)
		case r.URL.Path == "/v2/away/manifests/1":
			http.Redirect(w, r, "http://plain.example/", http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
		res := w.Result()
		res.Request = r
		return res, nil
	}))
	for _, x := range []struct {
		image spec.Image
		want  error
	}{
		{spec.Image{Source: "docker.io/library/web", Tag: "1"}, nil},
		{spec.Image{Source: "docker.io/library/web", Tag: "9"}, serverapps.ErrNotFound},
		{spec.Image{Source: "registry.example/open", Tag: "2"}, nil},
		{spec.Image{Source: "registry.example/open", Digest: digest}, nil},
		{spec.Image{Source: "registry.example/odd", Tag: "1"}, serverapps.ErrUnavailable},
		{spec.Image{Source: "registry.example/broken", Tag: "1"}, serverapps.ErrUnavailable},
		{spec.Image{Source: "registry.example/away", Tag: "1"}, serverapps.ErrUnavailable},
	} {
		got, err := g.Digest(t.Context(), x.image)
		if !errors.Is(err, x.want) || err == nil && got != digest {
			t.Errorf("%s: %q %v", x.image, got, err)
		}
	}
	if tokens != 2 {
		t.Error("tokens asked:", tokens)
	}
	realm = "http://auth.example/token"
	if _, err := g.Digest(t.Context(), spec.Image{Source: "docker.io/library/web", Tag: "1"}); !errors.Is(err, serverapps.ErrUnavailable) || tokens != 2 {
		t.Error("a token was asked without TLS", err)
	}
}

func TestARegistryIsNeverAtHome(t *testing.T) {
	t.Parallel()
	reached := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer srv.Close()
	_, err := serverapps.NewRegistry().Digest(t.Context(), spec.Image{Source: strings.TrimPrefix(srv.URL, "https://") + "/web", Tag: "1"})
	if !errors.Is(err, serverapps.ErrUnavailable) || reached {
		t.Fatal(err, reached)
	}
}

func TestFilesStayWithTheirPlans(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	f := serverapps.StoredFiles{Store: st}
	if _, err := f.Get(ctx, "notes", ""); !errors.Is(err, serverapps.ErrNotFound) {
		t.Fatal(err)
	}
	put := func(compose string) string {
		t.Helper()
		tree, err := f.Put(ctx, st.Q, "notes", serverapps.ServerAppFiles{Compose: compose, Answers: map[string]string{"A": "b"}}, serverapps.By{})
		if err != nil {
			t.Fatal(err)
		}
		return tree
	}
	kept := put("1")
	if err := st.Q.ServerAppCreate(ctx, db.ServerAppCreateParams{ID: "notes", Title: "Notes", State: "draft"}); err != nil {
		t.Fatal(err)
	}
	if err := st.Q.ServerAppPlanPut(ctx, db.ServerAppPlanPutParams{App: "notes", Hash: "h", Plan: "{}", Tree: kept}); err != nil {
		t.Fatal(err)
	}
	dropped := put("2")
	put("3")
	if again := put("1"); again != kept {
		t.Fatal(again)
	}
	if got, err := f.Get(ctx, "notes", ""); err != nil || got.Compose != "1" || got.Answers["A"] != "b" {
		t.Fatal(got, err)
	}
	put("4")
	if got, err := f.Get(ctx, "notes", kept); err != nil || got.Compose != "1" {
		t.Fatal(got, err)
	}
	if _, err := f.Get(ctx, "notes", dropped); !errors.Is(err, serverapps.ErrNotFound) {
		t.Fatal(err)
	}
	if err := f.Remove(ctx, "notes"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Get(ctx, "notes", ""); !errors.Is(err, serverapps.ErrNotFound) {
		t.Fatal(err)
	}
}

type stuck struct{ asked int }

func (s *stuck) Digest(ctx context.Context, _ spec.Image) (string, error) {
	s.asked++
	<-ctx.Done()
	return "", ctx.Err()
}

func TestRegistriesThatNeverAnswerHaveOneLimitTogether(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	synctest.Test(t, func(t *testing.T) {
		d := &stuck{}
		m := serverapps.New(serverapps.Options{
			Store: r.st, Runtimes: serverappstest.Runtimes{}, Secrets: r.stash, Digests: d, Files: r.files,
			On: func(context.Context) bool { return true }, Now: time.Now, Log: store.NopLogger(),
		})
		began := time.Now()
		_, err := m.Check(t.Context(), "", serverapps.ServerAppFiles{Compose: version("1")})
		if !errors.Is(err, serverapps.ErrUnavailable) || time.Since(began) > 3*time.Minute || d.asked != 1 {
			t.Fatal(err, time.Since(began), d.asked)
		}
	})
}
