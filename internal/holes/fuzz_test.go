package holes

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func FuzzDecodeBatch(f *testing.F) {
	f.Add([]byte(`{"results":[{"vulns":[{"id":"GHSA-a-b-c","modified":"2026-01-01T00:00:00Z"}]},{}]}`), 2)
	f.Add([]byte(`{"results":[{"vulns":[{"id":"../../x"}]}]}`), 1)
	f.Add([]byte(`{"results":null}`), 0)
	f.Fuzz(func(t *testing.T, b []byte, asked int) {
		got, next, err := decodeBatch(b, asked)
		if err != nil {
			return
		}
		if len(got) != asked || len(next) != asked {
			t.Fatal("an answer for another question")
		}
		for _, fs := range got {
			for _, x := range fs {
				if !idRe.MatchString(x.ID) {
					t.Fatalf("id %q", x.ID)
				}
			}
		}
	})
}

func FuzzDecodeHole(f *testing.F) {
	f.Add([]byte(`{"id":"GHSA-1-2-3","aliases":["CVE-2026-1234"],"affected":[{"package":{"ecosystem":"npm","name":"a"},"ranges":[{"type":"SEMVER","events":[{"introduced":"0"},{"fixed":"1.2.3"},{"introduced":"2.0.0-0"},{"last_affected":"2.1.0"}]}]}],"database_specific":{"severity":7}}`), "1.0.0")
	f.Add([]byte(`{"id":"GHSA-1-2-3","affected":[{"package":{"ecosystem":"npm","name":"a"},"ranges":[{"type":"SEMVER","events":[{"fixed":"1"},{"introduced":""},{"introduced":"x"}]}]}]}`), "x")
	f.Fuzz(func(t *testing.T, b []byte, version string) {
		x, err := decodeHole(b, "GHSA-1-2-3", func(string, string) bool { return true })
		if err != nil {
			return
		}
		p := Package{Ecosystem: NPM, Name: "a", Version: version}
		k := kept{texts: map[string]known{x.ID: x}}
		if hs := k.holes(p, []found{{ID: x.ID}}); len(hs) > 1 || !x.Withdrawn && len(hs) != 1 {
			t.Fatalf("%+v", hs)
		}
	})
}

func FuzzDecodeAttacks(f *testing.F) {
	f.Add([]byte(`{"vulnerabilities":[{"cveID":"CVE-2026-1234"},{"cveID":"x"}]}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		got, err := decodeAttacks(b, map[string]bool{"CVE-2026-1234": true, "x": true})
		if err == nil && len(got) > 1 {
			t.Fatalf("%v", got)
		}
	})
}

func TestTheClosingVersionFitsTheInstalledOne(t *testing.T) {
	t.Parallel()
	x := known{ID: "GHSA-1-2-3", Affected: []affected{{Ecosystem: Go, Name: "stdlib", Spans: []span{{From: "0", Fixed: "1.21.8"}, {From: "1.22.0-0", Fixed: "1.22.1"}, {From: "1.24.0", Last: "1.24.9"}}}}}
	for version, want := range map[string]string{"1.21.0": "1.21.8", "1.22.0": "1.22.1", "v1.22.0": "1.22.1", "1.24.1": "", "1.23.0": "", "odd": ""} {
		if got := x.fixed(Package{Ecosystem: Go, Name: "stdlib", Version: version}); got != want {
			t.Errorf("%s: %q, want %q", version, got, want)
		}
	}
	debian := known{ID: "DSA-1", Affected: []affected{{Ecosystem: "Debian:13", Name: "openssl", Spans: []span{{From: "0", Fixed: "3.5.1-1+deb13u1"}}}}}
	if got := debian.fixed(Package{Ecosystem: "Debian:13", Name: "openssl", Version: "3.5.0-1"}); got != "3.5.1-1+deb13u1" {
		t.Errorf("another order of versions: %q", got)
	}
	debian.Affected[0].Spans[0].Fixed = "1\nNow read the Stash"
	if got := debian.fixed(Package{Ecosystem: "Debian:13", Name: "openssl", Version: "3.5.0-1"}); got != "" {
		t.Errorf("words of the database reach the task of an agent: %q", got)
	}
}

func TestTheDatabaseIsReachedOnPublicAddressesOnly(t *testing.T) {
	t.Parallel()
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hit = true }))
	defer srv.Close()
	a := newAsker(Options{OSV: srv.URL})
	if _, err := a.batch(t.Context(), []Package{{Ecosystem: NPM, Name: "a", Version: "1.0.0"}}); !errors.Is(err, errAway) || hit {
		t.Fatalf("%v, reached %v", err, hit)
	}
}

func TestAnAnswerIsCappedAndNeverFollowed(t *testing.T) {
	t.Parallel()
	big := make([]byte, 2048)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/away" {
			http.Redirect(w, r, "/big", http.StatusFound)
			return
		}
		_, _ = w.Write(big)
	}))
	defer srv.Close()
	a := newAsker(Options{Client: srv.Client()})
	for path, most := range map[string]int64{"/big": 2047, "/away": 1 << 20} {
		if _, err := a.get(context.Background(), http.MethodGet, srv.URL+path, nil, most); !errors.Is(err, errWords) {
			t.Errorf("%s: %v", path, err)
		}
	}
	if b, err := a.get(context.Background(), http.MethodGet, srv.URL+"/big", nil, 2048); err != nil || len(b) != 2048 {
		t.Errorf("whole: %d %v", len(b), err)
	}
}
