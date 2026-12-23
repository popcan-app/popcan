package home

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/store/storetest"
)

func setup(t *testing.T) *Service {
	t.Helper()
	st, err := store.Open(t.Context(), storetest.File(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return New(st, nil)
}

func static(name string, ws ...HomeWidget) WidgetSource {
	return SourceFunc{ID: name, Fn: func(context.Context) ([]HomeWidget, error) { return ws, nil }}
}

func ids(ws []HomeWidget) []string {
	out := []string{}
	for _, w := range ws {
		out = append(out, w.ID)
	}
	return out
}

func TestOrderAndLayout(t *testing.T) {
	s := setup(t)
	ctx := t.Context()
	s.Add(static("zeta", HomeWidget{ID: "a", Title: "A"}))
	s.Add(static("alpha", HomeWidget{ID: "b", Title: "B"}, HomeWidget{ID: "a", Title: "A"}))
	got, err := s.Widgets(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := "alpha:a,alpha:b,zeta:a"; strings.Join(ids(got.Items), ",") != want {
		t.Fatalf("default order %v", ids(got.Items))
	}
	err = s.SetLayout(ctx, []HomeLayoutEntry{{ID: "zeta:a", Size: "l", Tone: "solid"}, {ID: "alpha:b", Hidden: true}, {ID: "gone:x"}})
	if err != nil {
		t.Fatal(err)
	}
	got, _ = s.Widgets(ctx)
	if want := "zeta:a,alpha:a"; strings.Join(ids(got.Items), ",") != want {
		t.Fatalf("layout order %v", ids(got.Items))
	}
	if got.Items[0].Size != "l" || got.Items[0].Tone != "solid" || len(got.Hidden) != 1 || got.Hidden[0].ID != "alpha:b" || !got.Hidden[0].Hidden {
		t.Fatalf("looks %+v hidden %+v", got.Items[0], got.Hidden)
	}
	if hidden, err := s.Hidden(ctx); err != nil || len(hidden) != 1 || !hidden["alpha:b"] {
		t.Fatalf("hidden %v %v", hidden, err)
	}
	if err := s.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	if got, _ = s.Widgets(ctx); len(got.Hidden) != 0 || len(got.Items) != 3 {
		t.Fatalf("after reset %+v", got)
	}
}

func TestSetLayoutRejects(t *testing.T) {
	s := setup(t)
	tests := []struct {
		name string
		in   []HomeLayoutEntry
	}{
		{"no source", []HomeLayoutEntry{{ID: "x"}}},
		{"bad chars", []HomeLayoutEntry{{ID: "A:b"}}},
		{"duplicate", []HomeLayoutEntry{{ID: "a:b"}, {ID: "a:b"}}},
		{"size", []HomeLayoutEntry{{ID: "a:b", Size: "xl"}}},
		{"tone", []HomeLayoutEntry{{ID: "a:b", Tone: "neon"}}},
		{"too many", make([]HomeLayoutEntry, MaxWidgets*2+1)},
	}
	for _, tc := range tests {
		if err := s.SetLayout(t.Context(), tc.in); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}

func TestHostileSources(t *testing.T) {
	s := setup(t)
	many := make([]HomeWidget, MaxPerSource+5)
	for i := range many {
		many[i] = HomeWidget{ID: "w" + string(rune('a'+i)), Title: "T"}
	}
	s.Add(static("many", many...))
	s.Add(SourceFunc{ID: "boom", Fn: func(context.Context) ([]HomeWidget, error) { panic("x") }})
	s.Add(SourceFunc{ID: "fail", Fn: func(context.Context) ([]HomeWidget, error) { return nil, errors.New("x") }})
	s.Add(SourceFunc{ID: "Bad Name", Fn: func(context.Context) ([]HomeWidget, error) { return []HomeWidget{{ID: "a", Title: "A"}}, nil }})
	s.Add(static("many", HomeWidget{ID: "dup", Title: "dup source"}))
	s.Add(static("evil",
		HomeWidget{
			ID: "x", Title: "\u202eevil" + strings.Repeat("y", 500), Icon: "<script>", Accent: "#fff", Size: "xxl", Tone: "neon", Builtin: true,
			Body: HomeWidgetBody{
				Kind: "html", Link: "https://example.com", Current: math.Inf(1), Max: math.NaN(), Values: []float64{math.NaN(), 1}, Items: make([]HomeWidgetItem, 20),
				Args: map[string]string{"Bad Key": "v", "ok": strings.Repeat("z", 100)},
			},
		},
		HomeWidget{ID: "../x", Title: "bad id"},
		HomeWidget{ID: "notitle"},
		HomeWidget{ID: "x", Title: "duplicate"},
	))
	got, err := s.Widgets(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var evil []HomeWidget
	n := 0
	for _, w := range got.Items {
		switch w.Source {
		case "many":
			n++
		case "evil":
			evil = append(evil, w)
		case "boom", "fail", "Bad Name":
			t.Fatalf("unexpected source %s", w.Source)
		}
	}
	if n != MaxPerSource {
		t.Fatalf("per source cap: %d", n)
	}
	if len(evil) != 1 {
		t.Fatalf("evil widgets %v", ids(evil))
	}
	w := evil[0]
	if strings.ContainsRune(w.Title, '\u202e') || len([]rune(w.Title)) > maxTitle || w.Icon != "layout-grid" || w.Accent != "primary" || w.Size != "s" || w.Tone != "plain" || w.Builtin {
		t.Fatalf("not cleaned: %+v", w)
	}
	b := w.Body
	if b.Kind != "text" || b.Link != "" || b.Current != 0 || b.Max != 0 || b.Values[0] != 0 || len(b.Items) != MaxItems || len(b.Args) != 1 || len([]rune(b.Args["ok"])) > maxShort {
		t.Fatalf("body not cleaned: %+v", b)
	}
}

func TestBuiltins(t *testing.T) {
	s := setup(t)
	s.AddBuiltin(InboxSource(func(context.Context) InboxCounts { return InboxCounts{Needs: 2, Unread: 5} }))
	s.AddBuiltin(BackupSource(func(context.Context) BackupFacts { return BackupFacts{LastFinished: 100, LastOK: false, Count: 3} }))
	s.AddBuiltin(NewsSource(func(context.Context) NewsFacts { return NewsFacts{Off: true, Title: "x"} }))
	s.AddBuiltin(WalletSource(func(context.Context) int { return 0 }))
	got, err := s.Widgets(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if want := "backups:last,inbox:needs,wallet:needs"; strings.Join(ids(got.Items), ",") != want {
		t.Fatalf("builtins %v", ids(got.Items))
	}
	for _, w := range got.Items {
		if !w.Builtin {
			t.Fatalf("not builtin %+v", w)
		}
	}
	if got.Items[0].Accent != "danger" || got.Items[0].Body.Caption != "failed" {
		t.Fatalf("backup %+v", got.Items[0])
	}
	if got.Items[1].Body.Value != "2" || got.Items[1].Body.Args["unread"] != "5" {
		t.Fatalf("inbox %+v", got.Items[1])
	}
	if got.Items[2].Accent != "ok" {
		t.Fatalf("wallet %+v", got.Items[2])
	}
}

func FuzzClean(f *testing.F) {
	f.Add("a", "Title", "stat", "1", "s", 1.0, 2.0)
	f.Add("", "", "", "", "", math.NaN(), math.Inf(-1))
	f.Add("b", "T", "cta", "a#b", "m", 0.0, 0.0)
	f.Add("c", "T", "shortcuts", "x#y", "w", 0.0, 0.0)
	f.Fuzz(func(t *testing.T, id, title, kind, value, size string, cur, mx float64) {
		w, ok := clean("src", false, HomeWidget{ID: id, Title: title, Size: size, Skill: value, Body: HomeWidgetBody{
			Kind: kind, Value: value, Current: cur, Max: mx, Values: []float64{cur, mx}, Action: title, Run: value,
			Shortcuts: []HomeWidgetShortcut{{ID: id, Label: title, Icon: value, Run: value}},
			Shots:     []HomeWidgetShot{{ID: id, Label: title, Run: value}},
		}})
		if !ok {
			return
		}
		if (w.Body.Run != "" && !ValidRef(w.Body.Run)) || (w.Skill != "" && !ValidSlug(w.Skill)) {
			t.Fatalf("refs broken: %+v", w)
		}
		for _, sc := range w.Body.Shortcuts {
			if !ValidRef(sc.Run) {
				t.Fatalf("shortcut ref broken: %+v", sc)
			}
		}
		for _, sh := range w.Body.Shots {
			if sh.Run != "" && !ValidRun(sh.Run) {
				t.Fatalf("shot run broken: %+v", sh)
			}
		}
		if !validID(w.ID) || len([]rune(w.Title)) > maxTitle || len([]rune(w.Body.Value)) > maxShort {
			t.Fatalf("caps broken: %+v", w)
		}
		if math.IsNaN(w.Body.Current) || w.Body.Current > w.Body.Max || w.Body.Current < 0 {
			t.Fatalf("progress broken: %+v", w.Body)
		}
	})
}

func TestValidRefAndRun(t *testing.T) {
	cases := []struct {
		in  string
		ref bool
		run bool
	}{
		{"greenleaf#activate", true, false},
		{"a#_x9", true, false},
		{"greenleaf#meta", false, false},
		{"types#run", false, false},
		{"Greenleaf#run", false, false},
		{"green-#run", false, false},
		{"green#9run", false, false},
		{"green#run#x", false, false},
		{"javascript:alert(1)#x", false, false},
		{"../x#y", false, false},
		{"g#" + strings.Repeat("a", 65), false, false},
		{"run_abcdefghijklmnop", false, true},
		{"run_ABCDEFGHIJKLMNOP", false, false},
		{"run_abc", false, false},
		{"", false, false},
	}
	for _, c := range cases {
		if ValidRef(c.in) != c.ref || ValidRun(c.in) != c.run {
			t.Errorf("%q: ref %v run %v", c.in, ValidRef(c.in), ValidRun(c.in))
		}
	}
}

func TestCleanActions(t *testing.T) {
	cases := []struct {
		name  string
		in    HomeWidget
		check func(HomeWidget) bool
	}{
		{
			"shortcuts kept",
			HomeWidget{ID: "a", Title: "A", Skill: "greenleaf", Body: HomeWidgetBody{Kind: "shortcuts", Shortcuts: []HomeWidgetShortcut{{ID: "p", Label: "Promos", Icon: "play", Accent: "ok", Run: "greenleaf#promos"}}}},
			func(w HomeWidget) bool {
				return w.Skill == "greenleaf" && len(w.Body.Shortcuts) == 1 && w.Body.Shortcuts[0].Icon == "play" && w.Body.Shortcuts[0].Run == "greenleaf#promos"
			},
		},
		{"hostile shortcuts dropped", HomeWidget{ID: "a", Title: "A", Body: HomeWidgetBody{Kind: "shortcuts", Shortcuts: []HomeWidgetShortcut{
			{ID: "x", Label: "X", Run: "https://example.com"},
			{ID: "", Label: "X", Run: "a#b"},
			{ID: "y", Label: "\u202e\x00", Run: "a#b"},
			{ID: "z", Label: "Z", Icon: "<img>", Accent: "#f00", Run: "a#b"},
			{ID: "z", Label: "dup", Run: "a#b"},
		}}}, func(w HomeWidget) bool {
			return len(w.Body.Shortcuts) == 1 && w.Body.Shortcuts[0].ID == "z" && w.Body.Shortcuts[0].Icon == "zap" && w.Body.Shortcuts[0].Accent == ""
		}},
		{"too many shortcuts", HomeWidget{ID: "a", Title: "A", Body: HomeWidgetBody{Kind: "shortcuts", Shortcuts: func() []HomeWidgetShortcut {
			out := []HomeWidgetShortcut{}
			for i := range 50 {
				out = append(out, HomeWidgetShortcut{ID: strings.Repeat("i", i+1), Label: "L", Run: "a#b"})
			}
			return out
		}()}}, func(w HomeWidget) bool { return len(w.Body.Shortcuts) == MaxItems }},
		{"shots", HomeWidget{ID: "a", Title: "A", Body: HomeWidgetBody{Kind: "gallery", Shots: []HomeWidgetShot{
			{ID: "g1", Label: "Offers", Failed: true, Run: "run_abcdefghijklmnop"},
			{ID: "g2", Label: "Cart", Run: "javascript:x"},
			{ID: "g3", Label: ""},
		}}}, func(w HomeWidget) bool {
			s := w.Body.Shots
			return len(s) == 2 && s[0].Run == "run_abcdefghijklmnop" && s[0].Failed && s[1].Run == ""
		}},
		{
			"cta kept",
			HomeWidget{ID: "a", Title: "A", Body: HomeWidgetBody{Kind: "cta", Text: "Scan the QR", Action: "Scan", Run: "cards#scan"}},
			func(w HomeWidget) bool {
				return w.Body.Kind == "cta" && w.Body.Run == "cards#scan" && w.Body.Action == "Scan"
			},
		},
		{
			"cta without a valid run becomes text",
			HomeWidget{ID: "a", Title: "A", Body: HomeWidgetBody{Kind: "cta", Text: "Scan", Action: "Go", Run: "/settings"}},
			func(w HomeWidget) bool { return w.Body.Kind == "text" && w.Body.Run == "" && w.Body.Action == "" },
		},
		{"bad skill", HomeWidget{ID: "a", Title: "A", Skill: "../etc"}, func(w HomeWidget) bool { return w.Skill == "" }},
	}
	for _, c := range cases {
		w, ok := clean("agents", false, c.in)
		if !ok || !c.check(w) {
			t.Errorf("%s: %+v", c.name, w)
		}
	}
	w, _ := clean("inbox", true, HomeWidget{ID: "a", Title: "A", Skill: "greenleaf"})
	if w.Skill != "" {
		t.Fatal("a built-in widget claimed a skill")
	}
}

func TestServerStats(t *testing.T) {
	s := setup(t)
	if st := s.Server(t.Context()); st.Available || st.CPU == nil {
		t.Fatalf("no reader %+v", st)
	}
	s.SetServer(readerFunc(func() ServerStats { return ServerStats{Available: true, CPU: make([]float64, 40)} }))
	if st := s.Server(t.Context()); len(st.CPU) != MaxCPUSamples {
		t.Fatalf("cap %d", len(st.CPU))
	}
}

type readerFunc func() ServerStats

func (f readerFunc) Server(context.Context) ServerStats { return f() }
