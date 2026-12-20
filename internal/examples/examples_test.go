package examples

import (
	"errors"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSearchFindsByTagTitleAndCode(t *testing.T) {
	cases := map[string]string{
		"weather":            "weather-now",
		"capture a document": "scan-docs",
		"exchange rate":      "currency-rate",
		"useAction check":    "shopping-list",
	}
	for q, want := range cases {
		got, err := Search(q, "", 3)
		if err != nil || len(got) == 0 || got[0].ID != want {
			t.Errorf("%q: %+v %v", q, got, err)
		}
	}
	pages, err := Search("", KindPage, 0)
	if err != nil || len(pages) == 0 || slices.ContainsFunc(pages, func(s Summary) bool { return s.Kind != KindPage }) {
		t.Fatalf("%+v %v", pages, err)
	}
	if got, _ := Search("zzzz-nothing", "", 0); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestAModuleHoldsOnlyItsCode(t *testing.T) {
	e, err := Get("weather-now")
	if err != nil {
		t.Fatal(err)
	}
	m := e.Module()
	if _, ok := m[Readme]; ok {
		t.Fatal("the README went into the module")
	}
	if _, ok := m[MetaFile]; ok {
		t.Fatal("meta.json went into the module")
	}
	for _, f := range []string{Entry, Test, Fixture} {
		if m[f] == "" {
			t.Fatalf("no %s", f)
		}
	}
	m[Entry] = "changed"
	if again, _ := Get("weather-now"); again.Files[Entry] == "changed" {
		t.Fatal("Get shares its files")
	}
	if _, err := Get("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestEveryExampleIsComplete(t *testing.T) {
	all, err := All()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range all {
		if !strings.HasPrefix(e.Files[Readme], "# ") || !strings.Contains(e.Files[Entry], "export default defineWidget") {
			t.Errorf("%s: a README with a title and one default widget", e.ID)
		}
		if strings.Contains(e.Files[Entry], "//") && !strings.Contains(e.Files[Entry], "https://") {
			t.Errorf("%s has comments", e.ID)
		}
	}
	topics, err := Topics()
	if err != nil || !slices.Contains(topics, "style") || !slices.Contains(topics, "modules") {
		t.Fatalf("%v %v", topics, err)
	}
	if _, err := Doc("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestABrokenCatalogueIsRefused(t *testing.T) {
	ok := fstest.MapFS{
		"catalogue/widget/a/README.md":    {Data: []byte("# A")},
		"catalogue/widget/a/index.tsx":    {Data: []byte("x")},
		"catalogue/widget/a/test.ts":      {Data: []byte("x")},
		"catalogue/widget/a/fixture.json": {Data: []byte("{}")},
		"catalogue/widget/a/meta.json":    {Data: []byte(`{"title":"A","summary":"S","tags":["t"]}`)},
		"catalogue/page":                  {Mode: fs.ModeDir | 0o755},
	}
	if _, err := read(ok); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(fstest.MapFS){
		"no test": func(m fstest.MapFS) { delete(m, "catalogue/widget/a/test.ts") },
		"bad meta": func(m fstest.MapFS) {
			m["catalogue/widget/a/meta.json"] = &fstest.MapFile{Data: []byte(`{"title":""}`)}
		},
		"bad fixture": func(m fstest.MapFS) { m["catalogue/widget/a/fixture.json"] = &fstest.MapFile{Data: []byte(`[`)} },
		"bad id":      func(m fstest.MapFS) { m["catalogue/widget/A_b/index.tsx"] = &fstest.MapFile{Data: []byte("x")} },
		"same id":     func(m fstest.MapFS) { m["catalogue/page/a/index.tsx"] = &fstest.MapFile{Data: []byte("x")} },
	} {
		m := maps.Clone(ok)
		change(m)
		if _, err := read(m); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}
