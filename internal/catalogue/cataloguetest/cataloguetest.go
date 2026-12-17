// Package cataloguetest is the conformance suite of internal/catalogue.
package cataloguetest

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/catalogue"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/textcap"
)

// Fixture is a source and what is known about it. A source that answers lists at least three apps; Query finds Known.
type Fixture struct {
	Source catalogue.Source
	Known  string
	Query  string
	// List finds at least three apps, for a source that answers nothing to an empty search.
	List string
	// Away is set for a source that cannot answer now.
	Away catalogue.Reason
}

// Run checks a source. factory starts a fresh one for every case.
func Run(t *testing.T, factory func(t *testing.T) Fixture) {
	t.Helper()
	for name, f := range map[string]func(*testing.T, Fixture){
		"info": info, "search": search, "pages": pages, "app": app, "strangers": strangers, "reviews": reviews, "files": files, "away": away,
	} {
		t.Run(name, func(t *testing.T) { f(t, factory(t)) })
	}
}

func isAway(err error) bool {
	e, ok := errors.AsType[*catalogue.UnavailableError](err)
	return ok && slices.Contains(catalogue.Reasons, e.Reason)
}

func info(t *testing.T, f Fixture) {
	in := f.Source.Info(t.Context())
	if in.ID == "" || in.Name == "" || in.Kind != catalogue.KindFDroid && in.Kind != catalogue.KindPlay {
		t.Fatalf("%+v", in)
	}
	if in.Available != (in.Reason == "") || in.Available != (f.Away == "") || in.Reason != f.Away {
		t.Fatalf("available and reason disagree: %+v", in)
	}
	_, down := f.Source.(catalogue.Downloader)
	_, inst := f.Source.(catalogue.Installer)
	if down == inst {
		t.Fatal("a source either gives files or installs by itself")
	}
}

func clean(t *testing.T, v any) {
	t.Helper()
	walk(t, reflect.ValueOf(v), "")
}

func walk(t *testing.T, v reflect.Value, at string) {
	t.Helper()
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			walk(t, v.Elem(), at)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			walk(t, v.Field(i), at+"."+v.Type().Field(i).Name)
		}
	case reflect.Array:
		for i := range v.Len() {
			walk(t, v.Index(i), at)
		}
	case reflect.Slice:
		if v.IsNil() {
			t.Errorf("%s is missing instead of empty", at)
		}
		for i := range v.Len() {
			walk(t, v.Index(i), at)
		}
	case reflect.String:
		s := v.String()
		if !textcap.Valid(s, 20_000) || textcap.Clean(s, 20_000) != s {
			t.Errorf("%s is not clean: %q", at, s)
		}
	}
}

func entry(t *testing.T, e catalogue.Entry, source string) {
	t.Helper()
	clean(t, e)
	if e.ID == "" || len(e.ID) > catalogue.MaxID || e.Source != source || !deviceapi.ValidPackage(e.Package) || e.Name == "" || e.Rating < 0 || e.Rating > 5 {
		t.Errorf("%+v", e)
	}
	picture(t, e.Icon)
}

func picture(t *testing.T, p catalogue.Picture) {
	t.Helper()
	if p.Ref != "" {
		t.Error("references are given by the server, not by a source")
	}
	if p.URL != "" && !web(p.URL, "https") {
		t.Errorf("picture address %q", p.URL)
	}
}

func web(raw string, schemes ...string) bool {
	u, err := url.Parse(raw)
	return err == nil && slices.Contains(schemes, u.Scheme) && u.Hostname() != "" && u.User == nil
}

func search(t *testing.T, f Fixture) {
	if f.Away != "" {
		t.Skip("not available")
	}
	id := f.Source.Info(t.Context()).ID
	p, err := f.Source.Search(t.Context(), catalogue.Query{Text: f.Query})
	if err != nil || len(p.Items) > catalogue.MaxPage || !slices.ContainsFunc(p.Items, func(e catalogue.Entry) bool { return e.ID == f.Known }) {
		t.Fatal(p, err)
	}
	for _, e := range p.Items {
		entry(t, e, id)
	}
	again, err := f.Source.Search(t.Context(), catalogue.Query{Text: f.Query})
	if err != nil || !reflect.DeepEqual(p, again) {
		t.Fatal("the same search gave another answer")
	}
	for _, q := range []string{"no such app at all 4711", "\x00\x1b[2J", "(((", strings.Repeat("%", catalogue.MaxQuery)} {
		if _, err := f.Source.Search(t.Context(), catalogue.Query{Text: q}); err != nil && !errors.Is(err, catalogue.ErrInvalid) {
			t.Errorf("%q: %v", q, err)
		}
	}
	if _, err := f.Source.Search(t.Context(), catalogue.Query{Text: strings.Repeat("x", catalogue.MaxQuery+1)}); !errors.Is(err, catalogue.ErrInvalid) {
		t.Errorf("a query without an end: %v", err)
	}
}

func pages(t *testing.T, f Fixture) {
	if f.Away != "" {
		t.Skip("not available")
	}
	seen, page := map[string]bool{}, ""
	for range 10_000 {
		p, err := f.Source.Search(t.Context(), catalogue.Query{Text: f.List, Size: 2, Page: page})
		if err != nil || len(p.Items) > 2 {
			t.Fatal(p, err)
		}
		for _, e := range p.Items {
			if seen[e.ID] {
				t.Fatalf("%s twice", e.ID)
			}
			seen[e.ID] = true
		}
		if page = p.Next; page == "" {
			break
		}
	}
	if len(seen) < 3 || page != "" {
		t.Fatal(len(seen), page)
	}
	if _, err := f.Source.Search(t.Context(), catalogue.Query{Text: f.List, Page: "-1; DROP"}); !errors.Is(err, catalogue.ErrInvalid) {
		t.Errorf("a made-up page: %v", err)
	}
}

func app(t *testing.T, f Fixture) {
	if f.Away != "" {
		t.Skip("not available")
	}
	a, err := f.Source.App(t.Context(), f.Known)
	if err != nil || a.ID != f.Known {
		t.Fatal(a, err)
	}
	clean(t, a)
	entry(t, a.Entry, f.Source.Info(t.Context()).ID)
	if len(a.Screenshots) > catalogue.MaxScreenshots || len(a.Versions) > catalogue.MaxVersions || len(a.Description) > catalogue.MaxBlocks {
		t.Fatal("over a cap")
	}
	for _, p := range a.Screenshots {
		picture(t, p)
	}
	for _, l := range []string{a.Links.Website, a.Links.Source, a.Links.Issues, a.Links.Changelog, a.Links.Donate, a.Links.Privacy, a.Links.Store, a.By.Website} {
		if l != "" && !web(l, "https", "http") {
			t.Errorf("link %q", l)
		}
	}
	if a.Installable == (a.NotInstallable != "") {
		t.Error("installable and its reason disagree")
	}
	suggested := 0
	for i, v := range a.Versions {
		if v.Code <= 0 || i > 0 && v.Code > a.Versions[i-1].Code {
			t.Errorf("versions out of order: %+v", v)
		}
		if v.Suggested {
			suggested++
		}
	}
	if a.Installable && suggested != 1 {
		t.Errorf("%d suggested versions", suggested)
	}
}

func strangers(t *testing.T, f Fixture) {
	for _, id := range []string{"", "com.example.nobody.has.this", "../../etc/passwd", "https://127.0.0.1/", strings.Repeat("a.", 4000), "\x00"} {
		if _, err := f.Source.App(t.Context(), id); !errors.Is(err, catalogue.ErrNotFound) && !isAway(err) {
			t.Errorf("%.40q: %v", id, err)
		}
		if d, ok := f.Source.(catalogue.Downloader); ok {
			if _, err := d.Open(t.Context(), id, 0); !errors.Is(err, catalogue.ErrNotFound) && !isAway(err) {
				t.Errorf("open %.40q: %v", id, err)
			}
		}
	}
}

func reviews(t *testing.T, f Fixture) {
	p, err := f.Source.Reviews(t.Context(), f.Known, "")
	switch {
	case f.Away != "":
		if !isAway(err) {
			t.Fatal(err)
		}
	case !f.Source.Info(t.Context()).Reviews:
		if !errors.Is(err, catalogue.ErrNoReviews) {
			t.Fatal(err)
		}
	case err != nil || len(p.Items) > catalogue.MaxPage:
		t.Fatal(p, err)
	default:
		clean(t, p)
		for _, r := range p.Items {
			if r.Stars < 1 || r.Stars > 5 {
				t.Errorf("%+v", r)
			}
		}
	}
}

func files(t *testing.T, f Fixture) {
	d, ok := f.Source.(catalogue.Downloader)
	if !ok || f.Away != "" {
		t.Skip("gives no files")
	}
	a, err := f.Source.App(t.Context(), f.Known)
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []int64{0, a.Versions[len(a.Versions)-1].Code} {
		x, err := d.Open(t.Context(), f.Known, code)
		if err != nil {
			t.Fatal(err)
		}
		h := sha256.New()
		n, err := io.Copy(h, x.Body)
		_ = x.Body.Close()
		if err != nil || n != x.Size || hex.EncodeToString(h.Sum(nil)) != x.SHA256 || x.Package != a.Package || code == 0 && !x.Version.Suggested || code != 0 && x.Version.Code != code {
			t.Fatalf("%d bytes of %+v, %v", n, x, err)
		}
	}
	if _, err := d.Open(t.Context(), f.Known, 1<<50); !errors.Is(err, catalogue.ErrNotFound) {
		t.Errorf("a version that is not there: %v", err)
	}
}

func away(t *testing.T, f Fixture) {
	if f.Away == "" {
		t.Skip("available")
	}
	if _, err := f.Source.Search(t.Context(), catalogue.Query{Text: "a"}); !isAway(err) {
		t.Fatal(err)
	}
	if _, err := f.Source.App(t.Context(), f.Known); !isAway(err) {
		t.Fatal(err)
	}
	if i, ok := f.Source.(catalogue.Installer); ok {
		if _, err := i.Install(t.Context(), catalogue.Order{ID: "a", Package: "com.example.shop", VersionCode: 1}, func(catalogue.Progress) {}); !isAway(err) {
			t.Fatal(err)
		}
	}
}
