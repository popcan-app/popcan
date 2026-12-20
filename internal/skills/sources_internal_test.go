package skills

import (
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/workspace"
)

func TestTheServerChecksSourcesAndActionsAgain(t *testing.T) {
	meta := Meta{Hosts: []string{"api.example.com"}}
	good := scripthost.SourceSpec{Every: "30m", Minutes: 30, Retry: "transient", Hosts: []string{"api.example.com"}}
	src := func(f func(s *scripthost.SourceSpec)) []scripthost.FnSpec {
		s := good
		f(&s)
		return []scripthost.FnSpec{{Name: "load", Needs: []string{"db", "net"}, Source: &s}}
	}
	if err := checkWork(meta, src(func(*scripthost.SourceSpec) {})); err != nil {
		t.Fatal(err)
	}
	for name, fns := range map[string][]scripthost.FnSpec{
		"every 5m":               src(func(s *scripthost.SourceSpec) { s.Every, s.Minutes = "5m", 5 }),
		"minutes that lie":       src(func(s *scripthost.SourceSpec) { s.Minutes = 600 }),
		"around hourly":          src(func(s *scripthost.SourceSpec) { s.Every, s.Minutes, s.Around = "hourly", 60, "07:00" }),
		"a bad around":           src(func(s *scripthost.SourceSpec) { s.Every, s.Minutes, s.Around = "daily", 1440, "7:0" }),
		"another window":         src(func(s *scripthost.SourceSpec) { s.Every, s.Minutes, s.Window = "daily", 1440, "night" }),
		"a retry":                src(func(s *scripthost.SourceSpec) { s.Retry = "always" }),
		"a host not in meta":     src(func(s *scripthost.SourceSpec) { s.Hosts = []string{"evil.example.org"} }),
		"hosts without net":      {{Name: "load", Needs: []string{"db"}, Source: &good}},
		"a view and a source":    {{Name: "load", Needs: []string{"db", "net"}, Source: &good, View: &scripthost.ViewSpec{Kind: "widget"}}},
		"a source with params":   {{Name: "load", Needs: []string{"db", "net"}, Source: &good, Params: []byte(`{"type":"object"}`)}},
		"pays without the risk":  {{Name: "buy", Needs: []string{"db"}, Action: &scripthost.ActionSpec{Pays: true}}},
		"an action and a source": {{Name: "buy", Needs: []string{"db", "net"}, Action: &scripthost.ActionSpec{}, Source: &good}},
	} {
		if err := checkWork(meta, fns); err == nil {
			t.Errorf("%s passed", name)
		}
	}
	many := make([]scripthost.FnSpec, MaxSources+1)
	for i := range many {
		many[i] = src(func(*scripthost.SourceSpec) {})[0]
	}
	if err := checkWork(meta, many); err == nil || !strings.Contains(err.Error(), "sources") {
		t.Fatalf("%d sources: %v", len(many), err)
	}
}

func TestAFunctionReachesOnlyItsOwnHosts(t *testing.T) {
	granted := []string{"a.example.com", "b.example.com"}
	if got := workHosts(scripthost.FnSpec{}, granted); strings.Join(got, ",") != "a.example.com,b.example.com" {
		t.Fatal(got)
	}
	if got := workHosts(scripthost.FnSpec{Source: &scripthost.SourceSpec{Hosts: []string{"b.example.com", "c.example.com"}}}, granted); strings.Join(got, ",") != "b.example.com" {
		t.Fatal(got)
	}
	if got := workHosts(scripthost.FnSpec{Action: &scripthost.ActionSpec{}}, granted); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestLooseWidgetsBecomeModulesInOneCommit(t *testing.T) {
	r := MemoryRepo(func() time.Time { return time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC) })
	seed := map[string]string{
		workspace.Ignore:           workspace.IgnoreText,
		"widgets/Weather Now.tsx":  "a",
		"widgets/spend.tsx":        "b",
		"widgets/notes.md":         "c",
		"widgets/old/index.ts":     "d",
		"widgets/kept/index.tsx":   "e",
		"workflows/spend/index.ts": "f",
		"shared/widgets/notes.md":  "g",
		"widgets/x.test.tsx":       "h",
	}
	r.mu.Lock()
	_, err := r.change("test", "x", "Owner", func(tr workspace.Tree) error {
		for p, src := range seed {
			b, err := r.putBlob(src)
			if err != nil {
				return err
			}
			tr[p] = b
		}
		return nil
	})
	r.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := r.Layout(nil); err != nil {
			t.Fatal(err)
		}
	}
	tr, err := r.main()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for p, b := range tr {
		if got[p], err = r.blob(b); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]string{
		workspace.Ignore:                workspace.IgnoreText,
		"widgets/weather-now/index.tsx": "a",
		"widgets/spend-2/index.tsx":     "b",
		"widgets/kept/index.tsx":        "e",
		"workflows/spend/index.ts":      "f",
		"shared/widgets/notes.md":       "g",
		"shared/widgets/2-notes.md":     "c",
		"shared/widgets/old/index.ts":   "d",
		"shared/widgets/x.test.tsx":     "h",
	}
	if !maps.Equal(got, want) {
		t.Fatalf("got %v", got)
	}
	h, err := r.History("weather-now", 10)
	if err != nil || len(h) != 1 || h[0].Message != LooseWidgets || h[0].Author != "Popcan" {
		t.Fatalf("%+v %v", h, err)
	}
	for p := range got {
		if err := workspace.CheckPath(p); err != nil && p != workspace.Ignore {
			t.Errorf("%s: %v", p, err)
		}
	}
}
