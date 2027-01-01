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
		"zzzz weather":       "weather-now",
		"wallet":             "loyalty-card",
		"loyalty":            "loyalty-card",
		"card":               "loyalty-card",
		"coupons":            "loyalty-card",
		"purchases":          "loyalty-card",
		"receipts":           "loyalty-card",
		"points":             "loyalty-card",
		"balance":            "loyalty-card",
		"purchase history":   "loyalty-card",
		"personal offers":    "loyalty-card",
		"category":           "loyalty-card",
		"weekly offers":      "loyalty-card",
		"promos":             "com-greenleaf-example",
		"downloads":          "files-to-app",
		"mcp":                "library",
	}
	for q, want := range cases {
		got, err := Search(q, "", 3)
		if err != nil || len(got) == 0 || got[0].ID != want {
			t.Errorf("%q: %+v %v", q, got, err)
		}
	}
	if got, _ := Search("loyalty card with coupons and purchases", "", 0); len(got) > 2 {
		t.Errorf("%d examples for one that fits", len(got))
	}
	pages, err := Search("", KindPage, 0)
	if err != nil || len(pages) == 0 || slices.ContainsFunc(pages, func(s Summary) bool { return s.Kind != KindPage }) {
		t.Fatalf("%+v %v", pages, err)
	}
	if got, _ := Search("zzzz", "", 0); len(got) != 0 {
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
		if !strings.HasPrefix(e.Files[Readme], "# ") {
			t.Errorf("%s: a README with a title", e.ID)
		}
		if e.Kind == KindSkill || e.Kind == KindService {
			continue
		}
		if !strings.Contains(e.Files[Entry], "export default defineWidget") {
			t.Errorf("%s: one default widget", e.ID)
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

func TestTheGuideThatFitsBestAnswers(t *testing.T) {
	for topic, want := range map[string]string{
		"loyalty":          "wallet",
		"wallet card":      "wallet",
		"coupons":          "wallet",
		"purchase history": "wallet",
		"receipts":         "wallet",
		"weekly offers":    "wallet",
		"source":           "sources",
		"house style":      "style",
	} {
		got, err := Doc(topic)
		doc, _ := Doc(want)
		if err != nil || !strings.HasPrefix(got, "The guide that fits best is "+want+" ") || !strings.HasSuffix(got, doc) {
			t.Errorf("%q: %.80q %v", topic, got, err)
		}
	}
	for _, topic := range []string{"", "nope", "a", "skill"} {
		if _, err := Doc(topic); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q: %v", topic, err)
		}
	}
}

// A program from outside takes 10000 bytes at once: 9600 of the text and the line that says how to go on.
func TestTheWalletGuideHasItsCodeInTheFirstAnswer(t *testing.T) {
	d, err := Doc("wallet")
	if code := strings.Index(d, "\n## Its types and tests"); err != nil || code < 0 || code > 9600 || len(d) > 2*9600 || strings.Contains(d, "{{") {
		t.Fatalf("%d bytes, the code ends at %d, %v", len(d), code, err)
	}
	for _, want := range []string{"`db.ts`", "`sync.ts`", "`parse.ts`", "`shapes.ts`", "categories", "`ask`", "row:", "traffic.replay", "defineWallet", "tasks_schedule", "`types.ts`", "`sync.test.ts`", "interface FlowFilter"} {
		if !strings.Contains(d, want) {
			t.Errorf("the guide lost %s", want)
		}
	}
	if _, err := withCode("{{nope: index.ts}}", nil); err == nil {
		t.Error("a guide may name an example that is not there")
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
		"catalogue/skill/b/README.md":     {Data: []byte("# B")},
		"catalogue/skill/b/index.ts.txt":  {Data: []byte("x")},
		"catalogue/skill/b/meta.json":     {Data: []byte(`{"title":"B","summary":"S","tags":["t"]}`)},
		"catalogue/service":               {Mode: fs.ModeDir | 0o755},
	}
	if _, err := read(ok); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(fstest.MapFS){
		"no test": func(m fstest.MapFS) { delete(m, "catalogue/widget/a/test.ts") },
		"no code": func(m fstest.MapFS) { delete(m, "catalogue/skill/b/index.ts.txt") },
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
