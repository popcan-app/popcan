package shelf_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/shelf/shelftest"
)

// unknown are the apps nobody found a licence of. Nothing is said about it on their page.
var unknown = []string{"fileflows", "jdownloader2", "pdfding", "resilio-sync", "stremio"}

func TestTheShopNamesWhoMakesAnApp(t *testing.T) {
	t.Parallel()
	s := did[*shelf.Shelf](t)(shelf.Embedded())
	names := []string{}
	for _, a := range s.Apps() {
		names = append(names, a.Name)
		f := s.Facts(a.Name)
		if len(f.Pictures) == 0 || f.Docs == "" || a.About.Licence != f.Licence {
			t.Errorf("%s: %+v, and we say %s", a.Name, f, a.About.Licence)
		}
	}
	for _, o := range s.Offered() {
		names = append(names, o.Name)
	}
	has := map[string]int{}
	for _, name := range names {
		f := s.Facts(name)
		if f.Maker == "" || f.Docs == "" && f.Code == "" && f.Site == "" {
			t.Errorf("%s: nobody knows who makes it: %+v", name, f)
		}
		for _, u := range unknown {
			if u == name && f.Licence != "" {
				t.Errorf("%s has a licence", name)
			}
		}
		if f.Licence == "" && !strings.Contains(strings.Join(unknown, " "), name) {
			t.Errorf("%s has no licence", name)
		}
		for _, p := range f.Pictures {
			if at := p.Address(s.Source()); at == "" || strings.HasSuffix(strings.ToLower(at), ".svg") || p.Width*p.Height > 16_000_000 {
				t.Errorf("%s: %+v at %q", name, p, at)
			}
		}
		for what, known := range map[string]bool{"site": f.Site != "", "code": f.Code != "", "docs": f.Docs != "", "licence": f.Licence != "", "pictures": len(f.Pictures) > 0} {
			if known {
				has[what]++
			}
		}
	}
	t.Logf("%d apps: %v", len(names), has)
}

func TestWordsOfStrangersStandOnlyAsPlainNamesAndLinks(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]bool{
		"": true, "Jakub Vr\u00e1na": true, "PostgreSQL Global Dev't Group": true, " a": false, "a\nb": false, "a\u202eb": false, "a\u0000": false, "\xff": false, strings.Repeat("a", 81): false,
	} {
		if shelf.PlainName(s) != want {
			t.Errorf("name %q", s)
		}
	}
	for s, want := range map[string]bool{
		"https://example.org": true, "https://example.org/a/b?c=d#e": true,
		"": false, "http://example.org": false, "javascript:alert(1)": false, "https://a:b@example.org": false, "https://localhost/a": false, "https://example.org:8443/": false,
		"https://example.org/a b": false, "https://example.org/\"x": false, "https://ex\u0430mple.org/": false, "//example.org": false, "https://example.org/" + strings.Repeat("a", 200): false,
	} {
		if shelf.PlainLink(s) != want {
			t.Errorf("link %q", s)
		}
	}
}

func TestAPictureComesFromARepositoryAtACommit(t *testing.T) {
	t.Parallel()
	const commit = "0123456789012345678901234567890123456789"
	src := shelf.Source{Files: "https://raw.githubusercontent.com/a/list/" + commit + "/Apps/"}
	for from, want := range map[string]string{
		"App/one 1.png": src.Files + "App/one%201.png",
		"https://raw.githubusercontent.com/a/b/" + commit + "/x.png":             "https://raw.githubusercontent.com/a/b/" + commit + "/x.png",
		"https://raw.githubusercontent.com/a/b/main/x.png":                       "",
		"https://example.org/a/b/" + commit + "/x.png":                           "",
		"https://raw.githubusercontent.com.example.org/a/b/" + commit + "/x.png": "",
		"../../../../b/" + commit + "/x.png":                                     "",
		"App/x.png?y":                                                            src.Files + "App/x.png%3Fy",
		"https://raw.githubusercontent.com/a/b/" + commit + "/x.png?y":           "",
	} {
		if got := (shelf.Picture{From: from}).Address(src); got != want {
			t.Errorf("%s: %q", from, got)
		}
	}
}

func TestAShelfWithAWrongFactIsRefused(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(shelf.Facts) shelf.Facts{
		"a site without https":     func(f shelf.Facts) shelf.Facts { f.Site = "http://example.org"; return f },
		"a licence nobody read":    func(f shelf.Facts) shelf.Facts { f.LicenceRead = ""; return f },
		"a day that is none":       func(f shelf.Facts) shelf.Facts { f.LicenceRead = "yesterday"; return f },
		"a name with a line break": func(f shelf.Facts) shelf.Facts { f.Maker = "a\nb"; return f },
		"a picture without a sum":  func(f shelf.Facts) shelf.Facts { f.Pictures[0].Sum = ""; return f },
		"a picture of elsewhere":   func(f shelf.Facts) shelf.Facts { f.Pictures[0].From = "https://example.org/a.png"; return f },
		"too many pictures":        func(f shelf.Facts) shelf.Facts { f.Pictures = append(f.Pictures, f.Pictures...); return f },
	} {
		from := shelftest.Files(t, nil)
		all := map[string]shelf.Facts{}
		if err := json.Unmarshal(from[shelf.FactsFile].Data, &all); err != nil {
			t.Fatal(err)
		}
		all["album"] = change(all["album"])
		from[shelf.FactsFile] = &fstest.MapFile{Data: did[[]byte](t)(json.Marshal(all))}
		if _, err := shelf.Load(from); !errors.Is(err, shelf.ErrShelf) {
			t.Error(name, err)
		}
	}
	from := shelftest.Files(t, nil)
	from[shelf.FactsFile] = &fstest.MapFile{Data: []byte(`{"lights":{}}`)}
	if _, err := shelf.Load(from); !errors.Is(err, shelf.ErrShelf) {
		t.Error("an app that is not offered", err)
	}
}
