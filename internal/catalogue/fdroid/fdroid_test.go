package fdroid

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/appupdates"
	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/catalogue/cataloguetest"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store"
)

type m = map[string]any

const known = "com.example.notes"

func digest(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func apk(pkg string, code int) []byte { return fmt.Appendf(nil, "PK apk of %s %d", pkg, code) }

func versionOf(pkg string, code int, extra m) m {
	b := apk(pkg, code)
	v := m{
		"added":    1_700_000_000_000,
		"file":     m{"name": fmt.Sprintf("/%s_%d.apk", pkg, code), "sha256": digest(b), "size": len(b)},
		"manifest": m{"versionName": fmt.Sprintf("1.%d", code), "versionCode": code, "usesSdk": m{"minSdkVersion": 26, "targetSdkVersion": 35}, "signer": m{"sha256": []string{strings.Repeat("ab", 32)}}, "usesPermission": []m{{"name": "android.permission.INTERNET"}}},
		"whatsNew": m{"en-US": fmt.Sprintf("* Change %d", code)},
	}
	maps.Copy(v, extra)
	return v
}

func indexDoc() []byte {
	native := versionOf(known, 13, nil)
	native["manifest"].(m)["nativecode"] = []string{"mips"}
	b, _ := json.Marshal(m{
		"repo": m{"name": m{"en-US": "Example"}, "antiFeatures": m{"NonFreeNet": m{"name": m{"en-US": "Non-free network"}}}, "categories": m{"Writing": m{"name": m{"en-US": "Writing & notes"}}}},
		"packages": m{
			known: m{
				"metadata": m{
					"name": m{"de": "Notizen", "en-US": "Notes"}, "summary": m{"en-US": "Keep\u202e short <b>notes</b>"}, "description": m{"en-US": "<p>Write it down.</p><ul><li>Fast</li></ul><script>alert(1)</script>"},
					"icon": m{"en-US": m{"name": "/" + known + "/en-US/icon.png"}}, "screenshots": m{"phone": m{"en-US": []m{{"name": "/" + known + "/en-US/phoneScreenshots/1.png"}, {"name": "/../../etc/passwd"}, {"name": "//evil.example/x.png"}, {"name": "https://evil.example/x.png"}}}},
					"categories": []string{"Writing"}, "added": 1_600_000_000_000, "lastUpdated": 1_700_000_000_000, "license": "GPL-3.0-only", "authorName": "A. Writer", "authorEmail": "a@example.com",
					"webSite": "https://notes.example/", "sourceCode": "https://code.example/notes", "issueTracker": "javascript:alert(1)", "donate": []string{"bitcoin:x", "https://notes.example/donate"}, "preferredSigner": strings.Repeat("ab", 32),
				},
				"versions": m{"a": versionOf(known, 12, m{"antiFeatures": m{"NonFreeNet": m{"en-US": "Talks to a server"}}}), "b": versionOf(known, 11, nil), "c": versionOf(known, 14, m{"releaseChannels": []string{"Beta"}}), "d": native},
			},
			"com.example.todo":     m{"metadata": m{"name": m{"en-US": "To do"}, "summary": m{"en-US": "Lists and notes"}, "lastUpdated": 5000}, "versions": m{"a": versionOf("com.example.todo", 1, nil)}},
			"com.example.bare":     m{"versions": m{"a": versionOf("com.example.bare", 1, nil)}},
			"com.example.odd":      m{"metadata": m{"name": "not a map"}, "versions": m{"a": versionOf("com.example.odd", 1, nil)}},
			"com.example.noapk":    m{"metadata": m{"name": m{"en-US": "Nothing"}}, "versions": m{}},
			"../../com.example.up": m{"versions": m{"a": versionOf("com.example.up", 1, nil)}},
		},
	})
	return b
}

type server struct {
	index atomic.Pointer[[]byte]
	hits  atomic.Int32
	bad   atomic.Bool
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	index := *s.index.Load()
	switch name := strings.TrimPrefix(r.URL.Path, "/repo"); name {
	case "/entry.json":
		s.hits.Add(1)
		sum := digest(index)
		if s.bad.Load() {
			sum = strings.Repeat("0", 64)
		}
		_ = json.NewEncoder(w).Encode(m{"index": m{"name": "/index-v2.json", "sha256": sum, "size": len(index)}})
	case "/index-v2.json":
		_, _ = w.Write(index)
	default:
		var code int
		pkg, rest, _ := strings.Cut(strings.TrimPrefix(name, "/"), "_")
		_, _ = fmt.Sscanf(rest, "%d.apk", &code)
		_, _ = w.Write(apk(pkg, code))
	}
}

type env struct {
	*Source
	web *server
	now *time.Time
	dir string
	o   Options
}

func setup(t testing.TB) env {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	web := &server{}
	doc := indexDoc()
	web.index.Store(&doc)
	srv := httptest.NewTLSServer(web)
	t.Cleanup(func() { srv.Close(); _ = st.Close() })
	now := time.Unix(1_800_000_000, 0)
	clock := func() time.Time { return now }
	up := appupdates.New(st.Q, srv.Client(), clock, func(context.Context) ([]deviceapi.Package, error) { return nil, nil })
	o := Options{ID: "fdroid", Name: "F-Droid", Base: srv.URL + "/repo", Dir: t.TempDir(), Arch: "arm64", Repo: up, Now: clock}
	s := New(o)
	t.Cleanup(func() { _ = s.Close() })
	return env{Source: s, web: web, now: &now, dir: o.Dir, o: o}
}

func loaded(t testing.TB) env {
	t.Helper()
	e := setup(t)
	if err := e.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestConformance(t *testing.T) {
	cataloguetest.Run(t, func(t *testing.T) cataloguetest.Fixture {
		return cataloguetest.Fixture{Source: loaded(t).Source, Known: known, Query: "notes"}
	})
}

func TestAStorePage(t *testing.T) {
	e := loaded(t)
	a, err := e.App(t.Context(), known)
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "Notes" || a.Summary != "Keep short <b>notes</b>" || a.License != "GPL-3.0-only" || a.By.Email != "a@example.com" || len(a.Description) != 2 || a.Description[1].Kind != "item" {
		t.Errorf("%+v", a)
	}
	if a.Links.Issues != "" || a.Links.Donate != "https://notes.example/donate" || a.Links.Source == "" {
		t.Errorf("%+v", a.Links)
	}
	if len(a.Screenshots) != 1 || a.Screenshots[0].URL != e.o.Base+"/"+known+"/en-US/phoneScreenshots/1.png" || a.Icon.URL == "" {
		t.Errorf("%+v", a.Screenshots)
	}
	if len(a.AntiFeatures) != 1 || a.AntiFeatures[0] != (catalogue.AntiFeature{ID: "NonFreeNet", Name: "Non-free network", Reason: "Talks to a server"}) || a.Categories[0] != "Writing & notes" {
		t.Errorf("%+v %v", a.AntiFeatures, a.Categories)
	}
	codes := []int64{}
	for _, v := range a.Versions {
		codes = append(codes, v.Code)
		if v.Suggested != (v.Code == 12) || v.Fits != (v.Code != 13) || v.Beta != (v.Code == 14) {
			t.Errorf("%+v", v)
		}
	}
	if !slices.Equal(codes, []int64{14, 13, 12, 11}) || len(a.WhatsNew) != 1 || a.WhatsNew[0].Text != "Change 12" {
		t.Error(codes, a.WhatsNew)
	}
}

func TestSearchOrder(t *testing.T) {
	e := loaded(t)
	for q, want := range map[string]string{"notes": known + " com.example.todo", "NOTES  keep": known, "com.example.todo": "com.example.todo", "": known + " com.example.todo com.example.bare", "nothing": ""} {
		p, err := e.Search(t.Context(), catalogue.Query{Text: q})
		var got []string
		for _, x := range p.Items {
			got = append(got, x.Package)
		}
		if err != nil || strings.Join(got, " ") != want {
			t.Errorf("%q: %v %v", q, got, err)
		}
	}
	p, err := e.Search(t.Context(), catalogue.Query{Text: known})
	if err != nil || p.Items[0].License != "GPL-3.0-only" || p.Items[0].Size != int64(len(apk(known, 12))) {
		t.Errorf("a result without its licence or size: %+v %v", p.Items, err)
	}
}

func TestBuildsThatShareACode(t *testing.T) {
	vs := []catalogue.Version{{Code: 4, Name: "unfit"}, {Code: 4, Name: "other signer", Fits: true}, {Code: 4, Name: "right", Fits: true, Suggested: true}, {Code: 3, Name: "old unfit"}, {Code: 3, Name: "old", Fits: true}}
	for code, want := range map[int64]string{0: "right", 4: "right", 3: "old"} {
		if i := choose(vs, code); i < 0 || vs[i].Name != want {
			t.Errorf("%d: %d", code, i)
		}
	}
	if choose(vs, 9) != -1 {
		t.Error("a version nobody has")
	}
}

func TestTheIndexIsKeptAndRefreshed(t *testing.T) {
	e := setup(t)
	if _, err := e.Search(t.Context(), catalogue.Query{}); !errors.Is(err, catalogue.ErrNotFound) && e.Info(t.Context()).Reason != catalogue.ReasonLoading && e.Info(t.Context()).Apps == 0 {
		t.Fatal(err)
	}
	if err := e.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	hits := e.web.hits.Load()
	if err := e.Close(); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(e.dir, "apps-stray.bin"), []byte("x"), 0o600)
	again := New(e.o)
	if _, err := again.App(t.Context(), known); err != nil || e.web.hits.Load() != hits {
		t.Fatal("the kept index was not used", err)
	}
	if left, _ := filepath.Glob(filepath.Join(e.dir, "apps-*.bin")); len(left) != 1 {
		t.Fatal(left)
	}
	e.web.bad.Store(true)
	if err := again.Refresh(t.Context()); err == nil {
		t.Fatal("an index with another checksum was taken")
	}
	if _, err := again.App(t.Context(), known); err != nil {
		t.Fatal("the old index was lost", err)
	}
	e.web.bad.Store(false)
	*e.now = e.now.Add(48 * time.Hour)
	if err := again.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(e.dir, "apps-*.bin")); len(left) != 1 {
		t.Fatal(left)
	}
	_ = again.Close()
	p := filepath.Join(e.dir, "index.json")
	_ = os.WriteFile(p, fmt.Appendf(nil, `{"format":%d,"base":%q,"body":"../../etc/passwd"}`, format, e.o.Base), 0o600)
	broken := New(e.o)
	defer broken.Close()
	if in := broken.Info(t.Context()); in.Apps != 0 {
		t.Fatalf("%+v", in)
	}
}

func TestABrokenRepositoryIsNotAskedWithoutEnd(t *testing.T) {
	e := setup(t)
	e.web.bad.Store(true)
	if err := e.Refresh(t.Context()); err == nil {
		t.Fatal("taken")
	}
	hits := e.web.hits.Load()
	for range 20 {
		if _, err := e.Search(t.Context(), catalogue.Query{}); err == nil {
			t.Fatal("answered")
		}
	}
	if e.web.hits.Load() != hits || e.Info(t.Context()).Reason != catalogue.ReasonBroken {
		t.Fatalf("%d requests, %+v", e.web.hits.Load()-hits, e.Info(t.Context()))
	}
}

// bigRepo streams an index of about size bytes without holding it, as F-Droid's 75 MB one.
type bigRepo struct {
	size int
	peak uint64
	base uint64
}

func (b *bigRepo) ReadIndex(_ context.Context, _ string, sink appupdates.Sink) error {
	r, w := io.Pipe()
	go func() {
		text := strings.Repeat("A line of a description that says very little. ", 60)
		_, _ = io.WriteString(w, `{"repo":{"name":{"en-US":"Big"}},"packages":{`)
		for n, i := 0, 0; n < b.size; i++ {
			pkg := fmt.Sprintf("com.example.app%05d", i)
			meta := m{"name": m{"en-US": fmt.Sprintf("App %d", i)}, "summary": m{"en-US": "An app"}, "description": m{}}
			for _, l := range []string{"en-US", "de", "fr", "es", "ja"} {
				meta["description"].(m)[l] = text
			}
			doc, _ := json.Marshal(m{"metadata": meta, "versions": m{"a": versionOf(pkg, 1, nil), "b": versionOf(pkg, 2, nil)}})
			sep := ","
			if i == 0 {
				sep = ""
			}
			k, _ := fmt.Fprintf(w, `%s%q:%s`, sep, pkg, doc)
			n += k
		}
		_, _ = io.WriteString(w, "}}")
		_ = w.Close()
	}()
	n := 0
	inner := sink.Package
	sink.Package = func(name string, raw json.RawMessage) error {
		if n++; n%200 == 0 {
			var s runtime.MemStats
			runtime.ReadMemStats(&s)
			b.peak = max(b.peak, s.HeapAlloc)
		}
		return inner(name, raw)
	}
	return appupdates.WalkIndex(r, sink)
}

func (b *bigRepo) Fetch(context.Context, string, appupdates.Version) (io.ReadCloser, error) {
	return nil, appupdates.ErrFetch
}

func TestABigIndexStaysOutOfMemory(t *testing.T) {
	if testing.Short() {
		t.Skip("reads 40 MB")
	}
	b := &bigRepo{size: 40 << 20}
	runtime.GC()
	var s runtime.MemStats
	runtime.ReadMemStats(&s)
	b.base = s.HeapAlloc
	src := New(Options{ID: "fdroid", Name: "Big", Base: "https://repo.example/repo", Dir: t.TempDir(), Repo: b, Now: time.Now})
	defer src.Close()
	if err := src.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	runtime.ReadMemStats(&s)
	kept, peak := int64(s.HeapAlloc)-int64(b.base), int64(b.peak)-int64(b.base)
	t.Logf("%d apps: %d KiB kept, %d KiB at the peak", src.Info(t.Context()).Apps, kept>>10, peak>>10)
	if kept > 8<<20 || peak > 48<<20 {
		t.Fatalf("%d MiB kept, %d MiB at the peak", kept>>20, peak>>20)
	}
}

func FuzzDecodePackage(f *testing.F) {
	var doc struct {
		Packages map[string]json.RawMessage `json:"packages"`
	}
	_ = json.Unmarshal(indexDoc(), &doc)
	f.Add([]byte(doc.Packages[known]))
	f.Add([]byte(`{"metadata":{"icon":{"x":{"name":"/a/../../b"}},"screenshots":{"phone":{}}},"versions":{"a":{"antiFeatures":{"<b>":{}}}}}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		r, ok := decodePackage(known, raw, "arm64")
		if !ok {
			return
		}
		if len(r.Files) != len(r.App.Versions) || len(r.App.Versions) > catalogue.MaxVersions || len(r.Shots) > catalogue.MaxScreenshots || len(r.App.Description) > catalogue.MaxBlocks {
			t.Fatal("caps")
		}
		for _, p := range append(slices.Clone(r.Shots), r.Icon) {
			if p != "" && (!strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || slices.Contains(strings.Split(p, "/"), "..")) {
				t.Fatal(p)
			}
		}
		b, err := pack(r)
		if err != nil {
			t.Fatal(err)
		}
		if len(b) > 0 {
			if _, err := unpack(b); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func FuzzDecodeRepo(f *testing.F) {
	f.Add([]byte(`{"name":{"en-US":"x"},"antiFeatures":{"Ads":{"name":{"en":"Ads"}}}}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		if x, err := decodeRepo(raw); err == nil && (len(x.Warnings) > maxTerms || len(x.Categories) > maxTerms) {
			t.Fatal("caps")
		}
	})
}
