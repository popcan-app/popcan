package serverapps_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/serverappstest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/store"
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
		case r.URL.Path == "/v2/quiet/manifests/1", r.URL.Path == "/v2/whole/manifests/1" && r.Method == http.MethodGet:
			if !strings.Contains(r.Header.Get("Accept"), "image.index") {
				t.Errorf("%s asked for %q", r.URL, r.Header.Get("Accept"))
			}
			if r.Method == http.MethodGet {
				_, _ = io.WriteString(w, "a manifest")
			}
		case r.URL.Path == "/v2/shut/manifests/1" && r.Method == http.MethodGet && r.Header.Get("Authorization") == "":
			w.Header().Set("WWW-Authenticate", `Bearer realm="https://token.example/"`)
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Host == "token.example":
			_, _ = io.WriteString(w, `{"token":"t"}`)
		case r.URL.Path == "/v2/shut/manifests/1" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, "a manifest")
		case r.URL.Path == "/v2/whole/manifests/1", r.URL.Path == "/v2/shut/manifests/1":
			w.WriteHeader(http.StatusMethodNotAllowed)
		case r.URL.Path == "/v2/large/manifests/1":
			_, _ = w.Write(make([]byte, 4<<20+1))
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
		{spec.Image{Source: "registry.example/large", Tag: "1"}, run.ErrRegistry},
		{spec.Image{Source: "registry.example/odd", Tag: "1"}, run.ErrRegistry},
		{spec.Image{Source: "registry.example/broken", Tag: "1"}, run.ErrRegistry},
		{spec.Image{Source: "registry.example/away", Tag: "1"}, run.ErrRegistry},
	} {
		got, err := g.Digest(t.Context(), x.image)
		if !errors.Is(err, x.want) || err == nil && got != digest {
			t.Errorf("%s: %q %v", x.image, got, err)
		}
	}
	if tokens != 2 {
		t.Error("tokens asked:", tokens)
	}
	sum := sha256.Sum256([]byte("a manifest"))
	for _, name := range []string{"quiet", "whole", "shut"} {
		if got, err := g.Digest(t.Context(), spec.Image{Source: "registry.example/" + name, Tag: "1"}); err != nil || got != "sha256:"+hex.EncodeToString(sum[:]) {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	realm = "http://auth.example/token"
	if _, err := g.Digest(t.Context(), spec.Image{Source: "docker.io/library/web", Tag: "1"}); !errors.Is(err, run.ErrRegistry) || tokens != 2 {
		t.Error("a token was asked without TLS", err)
	}
}

func TestARegistryIsNeverAtHome(t *testing.T) {
	t.Parallel()
	reached := false
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer srv.Close()
	_, err := serverapps.NewRegistry().Digest(t.Context(), spec.Image{Source: strings.TrimPrefix(srv.URL, "https://") + "/web", Tag: "1"})
	if !errors.Is(err, run.ErrRegistry) || reached {
		t.Fatal(err, reached)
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
		_, err := m.Check(t.Context(), "", serverapps.ServerAppFiles{Compose: version("1")}, owner)
		if !errors.Is(err, run.ErrRegistry) || time.Since(began) > 3*time.Minute || d.asked != 1 {
			t.Fatal(err, time.Since(began), d.asked)
		}
	})
}

func TestTheTagsAndTheNotesOfAnImage(t *testing.T) {
	t.Parallel()
	sum := func(c string) string { return "sha256:" + strings.Repeat(c, 64) }
	pages, busy, blobs := 0, 0, 0
	g := serverapps.NewRegistryOver(roundTrip(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		says := ""
		switch at := r.URL.Path; {
		case at == "/v2/web/tags/list" && r.URL.Query().Get("last") == "":
			w.Header().Set("Link", `</v2/web/tags/list?last=2&n=1000>; rel="next"`)
			says = `{"name":"web","tags":["1","2"]}`
		case at == "/v2/web/tags/list" && r.URL.Query().Get("last") == "2":
			says = `{"name":"web","tags":["3"]}`
		case at == "/v2/endless/tags/list":
			pages++
			w.Header().Set("Link", `</v2/endless/tags/list?last=`+strconv.Itoa(pages)+`>; rel="next"`)
			says = `{"tags":["` + strings.Repeat("1", pages) + `"]}`
		case at == "/v2/busy/tags/list":
			if busy++; busy < 3 {
				w.WriteHeader(http.StatusTooManyRequests)
			}
			says = `{"tags":["7"]}`
		case at == "/v2/odd/tags/list":
			says = "<html>"
		case at == "/v2/web/manifests/"+sum("a"):
			says = `{"manifests":[{"digest":"` + sum("f") + `","platform":{"os":"unknown"}},{"digest":"` + sum("b") + `","platform":{"os":"linux"}}]}`
		case at == "/v2/web/manifests/"+sum("b"):
			says = `{"config":{"digest":"` + sum("c") + `"}}`
		case at == "/v2/web/blobs/"+sum("c"):
			blobs++
			says = `{"config":{"Labels":{"org.opencontainers.image.source":"https://github.com/example/web.git?x=1"},"Volumes":{"/var/b":{},"/a":{}}}}`
		case at == "/v2/web/manifests/"+sum("d"):
			says = `{"annotations":{"org.opencontainers.image.source":"javascript:alert(1)","org.opencontainers.image.url":"https://web.example/news"}}`
		case at == "/v2/web/manifests/"+sum("e"):
			says = `{"annotations":{"org.opencontainers.image.url":"https://10.0.0.1/"},"config":{"digest":"../../x"}}`
		default:
			w.WriteHeader(http.StatusNotFound)
		}
		_, _ = io.WriteString(w, says)
		res := w.Result()
		res.Request = r
		return res, nil
	}))
	ask := func(name string) ([]string, error) {
		return g.Tags(t.Context(), spec.Image{Source: "registry.example/" + name, Tag: "1"})
	}
	if got, err := ask("web"); err != nil || strings.Join(got, " ") != "1 2 3" {
		t.Error(got, err)
	}
	if got, err := ask("endless"); err != nil || len(got) != pages || pages != 50 {
		t.Error(len(got), pages, err)
	}
	if got, err := ask("busy"); err != nil || len(got) != 1 {
		t.Error(got, err)
	}
	if _, err := ask("odd"); !errors.Is(err, run.ErrRegistry) {
		t.Error(err)
	}
	if _, err := ask("none"); !errors.Is(err, serverapps.ErrNotFound) {
		t.Error(err)
	}
	for c, want := range map[string]string{"a": "https://github.com/example/web/releases", "d": "https://web.example/news", "e": ""} {
		if got, err := g.Notes(t.Context(), spec.Image{Source: "registry.example/web", Digest: sum(c)}); err != nil || got != want {
			t.Errorf("%s: %q %v", c, got, err)
		}
	}
	was := blobs
	for range 2 {
		got, err := g.Volumes(t.Context(), spec.Image{Source: "registry.example/web", Tag: "1", Digest: sum("a")})
		if err != nil || !slices.Equal(got, []string{"/a", "/var/b"}) {
			t.Errorf("%q %v", got, err)
		}
	}
	if blobs != was+1 {
		t.Errorf("one image was read %d times", blobs-was)
	}
}

func TestARegistryWithTroubleIsAskedAgainAndNamed(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		codes []int
		want  error
		asked int
	}{
		"a moment":      {[]int{502, 503, 200}, nil, 3},
		"longer":        {[]int{502}, run.ErrRegistry, 3},
		"no more today": {[]int{429}, run.ErrRegistryLimit, 5},
		"shut":          {[]int{403}, serverapps.ErrNotFound, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				asked := 0
				g := serverapps.NewRegistryOver(roundTrip(func(r *http.Request) (*http.Response, error) {
					w := httptest.NewRecorder()
					w.Header().Set("Docker-Content-Digest", "sha256:"+strings.Repeat("ab", 32))
					w.WriteHeader(x.codes[min(asked, len(x.codes)-1)])
					asked++
					res := w.Result()
					res.Request = r
					return res, nil
				}))
				_, err := g.Digest(t.Context(), spec.Image{Source: "registry.example/web", Tag: "1"})
				if !errors.Is(err, x.want) || asked != x.asked || errors.Is(err, serverapps.ErrUnavailable) {
					t.Error(err, asked)
				}
			})
		})
	}
}
