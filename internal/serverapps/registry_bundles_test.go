package serverapps_test

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestTheSignedStatementsAboutAnImage(t *testing.T) {
	t.Parallel()
	sum := func(c string) string { return "sha256:" + strings.Repeat(c, 64) }
	const kind = `"artifactType":"application/vnd.dev.sigstore.bundle.v0.3+json"`
	about := func(what string) string {
		return `"annotations":{"dev.sigstore.bundle.predicateType":"` + what + `"}`
	}
	layer := func(c string) string {
		return `{"layers":[{"mediaType":"application/vnd.dev.sigstore.bundle.v0.3+json","digest":"` + sum(c) + `"}]}`
	}
	answers := map[string]string{
		"/v2/web/manifests/sha256-" + strings.Repeat("a", 64): `{"manifests":[
			{"digest":"` + sum("1") + `",` + kind + `,` + about("wanted") + `},
			{"digest":"` + sum("2") + `",` + kind + `,` + about("other") + `},
			{"digest":"` + sum("3") + `","artifactType":"text/plain",` + about("wanted") + `},
			{"digest":"../../x",` + kind + `,` + about("wanted") + `},
			{"digest":"` + sum("4") + `",` + kind + `,` + about("wanted") + `},
			{"digest":"` + sum("5") + `",` + kind + `,` + about("wanted") + `}]}`,
		"/v2/web/manifests/" + sum("1"):                       layer("c"),
		"/v2/web/manifests/" + sum("4"):                       layer("d"),
		"/v2/web/manifests/" + sum("5"):                       `{"layers":[]}`,
		"/v2/web/blobs/" + sum("c"):                           "older",
		"/v2/web/blobs/" + sum("d"):                           "newer",
		"/v2/list/referrers/" + sum("a"):                      `{"manifests":[{"digest":"` + sum("1") + `",` + kind + `,` + about("wanted") + `}]}`,
		"/v2/list/manifests/" + sum("1"):                      layer("c"),
		"/v2/list/blobs/" + sum("c"):                          "listed",
		"/v2/odd/manifests/sha256-" + strings.Repeat("a", 64): "<html>",
		"/v2/long/referrers/" + sum("a"):                      `{"manifests":[{"digest":"` + sum("1") + `",` + kind + `,` + about("wanted") + `}]}`,
		"/v2/long/manifests/" + sum("1"):                      layer("c"),
		"/v2/long/blobs/" + sum("c"):                          strings.Repeat("x", 1<<20+1),
	}
	g := serverapps.NewRegistryOver(roundTrip(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		said, ok := answers[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
		}
		_, _ = io.WriteString(w, said)
		res := w.Result()
		res.Request = r
		return res, nil
	}))
	for name, want := range map[string]string{"web": "newer older", "list": "listed", "none": ""} {
		got, err := g.Bundles(t.Context(), spec.Image{Source: "registry.example/" + name, Digest: sum("a")}, "wanted")
		words := make([]string, 0, len(got))
		for _, b := range got {
			words = append(words, string(b))
		}
		if err != nil || strings.Join(words, " ") != want {
			t.Errorf("%s: %q %v", name, words, err)
		}
	}
	for _, name := range []string{"odd", "long"} {
		if _, err := g.Bundles(t.Context(), spec.Image{Source: "registry.example/" + name, Digest: sum("a")}, "wanted"); !errors.Is(err, run.ErrRegistry) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := g.Bundles(t.Context(), spec.Image{Source: "registry.example/web", Tag: "1"}, "wanted"); !errors.Is(err, serverapps.ErrNotFound) {
		t.Error(err)
	}
}
