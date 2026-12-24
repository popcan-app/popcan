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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

func TestLooseWidgetsMoveInDraftsToo(t *testing.T) {
	t.Parallel()
	r := MemoryRepo(func() time.Time { return time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC) })
	put := func(tr workspace.Tree, files map[string]string) {
		for p, src := range files {
			b, err := r.putBlob(src)
			if err != nil {
				t.Fatal(err)
			}
			tr[p] = b
		}
	}
	r.mu.Lock()
	if _, err := r.change("test", "x", "Owner", func(tr workspace.Tree) error {
		put(tr, map[string]string{workspace.Ignore: workspace.IgnoreText, "widgets/foo.tsx": "a", "widgets/bar.tsx": "b"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	main, err := r.main()
	if err != nil {
		t.Fatal(err)
	}
	d := &draft{actor: "agent-1", notes: map[string]draftNote{"": note("Edit", "Agent", 1)}, main: main, base: maps.Clone(main), merged: maps.Clone(main)}
	put(d.merged, map[string]string{"widgets/foo.tsx": "a2", "widgets/baz.tsx": "z"})
	if err := r.storeDraft(d); err != nil {
		t.Fatal(err)
	}
	r.mu.Unlock()
	for range 2 {
		if err := r.Layout(nil); err != nil {
			t.Fatal(err)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	got, err := r.loadDraft("agent-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.conflicts) != 0 {
		t.Fatalf("conflicts %v", got.conflicts)
	}
	if ch := workspace.Changed(got.base, got.merged); strings.Join(ch, ",") != "widgets/baz/index.tsx,widgets/foo/index.tsx" {
		t.Fatalf("changed %v", ch)
	}
	want := map[string]string{workspace.Ignore: workspace.IgnoreText, "widgets/foo/index.tsx": "a2", "widgets/bar/index.tsx": "b", "widgets/baz/index.tsx": "z"}
	for p, b := range got.merged {
		src, err := r.blob(b)
		if err != nil || want[p] != src {
			t.Errorf("%s: %q %v", p, src, err)
		}
	}
	if len(got.merged) != len(want) || got.notes[""].Message != "Edit" {
		t.Fatalf("%v %+v", got.merged, got.notes)
	}
}

func TestSourceHostsMayBeUnderAPatternOfMeta(t *testing.T) {
	t.Parallel()
	meta := Meta{Hosts: []string{"*.example.com", "api.other.com"}}
	for h, ok := range map[string]bool{"api.example.com": true, "*.a.example.com": true, "*.example.com": true, "api.other.com": true, "example.com": false, "*.other.com": false, "evil.com": false} {
		fns := []scripthost.FnSpec{{Name: "load", Needs: []string{"db", "net"}, Source: &scripthost.SourceSpec{Every: "30m", Minutes: 30, Retry: "transient", Hosts: []string{h}}}}
		if err := checkWork(meta, fns); (err == nil) != ok {
			t.Errorf("%s: %v", h, err)
		}
	}
	got := workHosts(scripthost.FnSpec{Source: &scripthost.SourceSpec{Hosts: []string{"api.example.com", "evil.com"}}}, meta.Hosts)
	if strings.Join(got, ",") != "api.example.com" {
		t.Fatalf("%v", got)
	}
}
