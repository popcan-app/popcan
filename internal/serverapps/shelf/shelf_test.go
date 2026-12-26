package shelf_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/popcan-app/popcan/internal/serverapps/compose"
	"github.com/popcan-app/popcan/internal/serverapps/shelf"
	"github.com/popcan-app/popcan/internal/serverapps/shelf/shelftest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func TestTheShelf(t *testing.T) {
	t.Parallel()
	real, err := shelf.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range append(real.Apps(), shelftest.New(t).Apps()...) {
		answers := map[string]string{}
		read := func() (spec.Plan, []spec.Line) {
			return compose.Read(compose.Files{Compose: []byte(a.Compose)}, compose.Vars{PUID: "1000", PGID: "1000", TZ: "UTC", Answers: answers})
		}
		_, lines := read()
		open := spec.Unanswered(lines)
		for _, name := range open {
			answers[name] = "x"
		}
		p, lines := read()
		if spec.Blocked(lines) || p.App != a.Name || p.Web == nil {
			t.Errorf("%s: %q %v", a.Name, p.App, lines)
			continue
		}
		for _, s := range p.Services {
			if !s.Image.Fixed() || s.Image.Tag == "" || s.Image.Tag == "latest" {
				t.Errorf("%s: %s names no version and digest", a.Name, s.Image)
			}
		}
		asks := len(open)
		for _, s := range p.Secrets {
			if s.Ask != "" {
				asks++
			}
		}
		if asks > shelf.MaxAsks {
			t.Errorf("%s asks %d things", a.Name, asks)
		}
	}
}

func TestOnlyTheBytesSayWhatWasChecked(t *testing.T) {
	t.Parallel()
	s := shelftest.New(t)
	demo, ok := s.App("demo")
	if !ok || len(s.Apps()) != 1 || len(s.Others()) != 2 || len(s.Test("demo").Read) == 0 || s.Source().Commit == "" {
		t.Fatal(demo, ok)
	}
	if a, newest, ok := s.Of(demo.Compose); !ok || !newest || a.Name != "demo" {
		t.Error(a.Name, newest, ok)
	}
	for _, other := range []string{"", demo.Compose + "\n", strings.Replace(demo.Compose, "owner", "Owner", 1)} {
		if _, _, ok := s.Of(other); ok {
			t.Errorf("%q counts as checked", other)
		}
	}
	if _, _, ok := s.Mend(shelftest.Album + "\n"); ok {
		t.Error("a mend for another file")
	}
	var none shelf.Shelf
	if _, _, ok := none.Of(""); ok || len(none.Apps()) != 0 {
		t.Error("an empty shelf has an app")
	}
}

func TestAnEarlierFileIsKnown(t *testing.T) {
	t.Parallel()
	const before = "name: demo\n"
	from := fstest.MapFS{
		"apps/demo/compose.yaml": {Data: []byte("name: demo\nservices: {}\n")},
		"apps/demo/test.json":    {Data: []byte(`{"signIn":[{"method":"GET","path":"/","status":200}],"write":[{"method":"GET","path":"/","status":200}],"read":[{"method":"GET","path":"/","status":200}]}`)},
		"apps/demo/app.json":     {Data: []byte(`{"purpose":"notes","text":"Notes.","download":1,"disk":1,"processors":["amd64"],"earlier":["` + shelf.Sum(before) + `"]}`)},
		"mends/README.md":        {},
		"more.json":              {Data: []byte(`{"source":{"name":"","page":"","files":"","commit":"","licence":""},"apps":[]}`)},
	}
	s, err := shelf.Load(from)
	if err != nil {
		t.Fatal(err)
	}
	if a, newest, ok := s.Of(before); !ok || newest || a.Name != "demo" {
		t.Error(a.Name, newest, ok)
	}
	for file, text := range map[string]string{
		"apps/demo/app.json":     `{"purpose":"other","text":"Notes.","download":1,"disk":1,"processors":["amd64"],"earlier":[]}`,
		"apps/demo/test.json":    `{"run":"sh"}`,
		"apps/demo/compose.yaml": "",
		"mends/nobody.yaml":      "services: {}",
		"more.json":              `{"apps":[{"name":"x"}]}`,
	} {
		broken := fstest.MapFS{}
		for k, v := range from {
			broken[k] = v
		}
		broken[file] = &fstest.MapFile{Data: []byte(text)}
		if _, err := shelf.Load(broken); !errors.Is(err, shelf.ErrShelf) || !strings.Contains(err.Error(), file) {
			t.Errorf("%s: %v", file, err)
		}
	}
	if slices.Contains(shelf.Purposes, "") {
		t.Error("a purpose without a name")
	}
}
