package takes

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

func raw(s string) json.RawMessage {
	if s == "" {
		return nil
	}
	return json.RawMessage(s)
}

func touches(name string, _ json.RawMessage) bool { return name == "d.tap" }

func sample() Take {
	return Take{Format: Format, Ref: "a#b", On: "2026-12-30", Params: raw(`{}`), Returns: raw(`{"n":2}`), Calls: []Call{
		{Kind: kindCall, Name: "d.tree", Args: raw(`[0]`), Result: raw(`"first"`)},
		{Kind: kindCall, Name: "db.query", Args: raw(`["x"]`), Result: raw(`1`)},
		{Kind: kindCheck, Name: "open", Result: raw(`true`)},
		{Kind: kindCall, Name: "d.tap", Args: raw(`[0,{"id":"a","n":1}]`), Result: raw(`null`)},
		{Kind: kindCall, Name: "d.tree", Args: raw(`[0]`), Result: raw(`"second"`)},
		{Kind: kindCall, Name: "d.tree", Args: raw(`[0]`), Result: raw(`"third"`)},
	}}
}

func TestPlaying(t *testing.T) {
	t.Parallel()
	tree, tap, open := "d.tree [0]", `d.tap [0,{"n":1,"id":"a"}]`, "check open"
	for name, c := range map[string]struct {
		calls   []string
		answers string
		returns string
		want    string
	}{
		"as recorded":           {[]string{tree, open, tap, tree, tree}, "first true null second third", `{"n":2}`, ""},
		"a read less":           {[]string{open, tap, tree}, "true null second", `{"n":2}`, ""},
		"a read more":           {[]string{tree, tree, open, tap, tree, tree, tree}, "first first true null second third third", `{"n":2}`, ""},
		"a read moved up":       {[]string{open, tap}, "true null", `{"n":2}`, ""},
		"another value":         {[]string{open, tap}, "true null", `{"n":3}`, "$.n"},
		"no value":              {[]string{open, tap}, "true null", ``, "something else"},
		"another read":          {[]string{"d.tree [1]"}, "", `{"n":2}`, "no recorded answer to d.tree(1)"},
		"a change left out":     {[]string{tree, open}, "first true", `{"n":2}`, "at call 3: recorded d.tap("},
		"a change with another": {[]string{open, `d.tap [0,{"id":"b","n":1}]`}, "true", `{"n":2}`, "at call 3: recorded d.tap("},
		"a change twice":        {[]string{open, tap, tap}, "true null", `{"n":2}`, "recorded the end of the take, got d.tap("},
		"a new checkpoint":      {[]string{"check extra"}, "", `{"n":2}`, `got checkpoint("extra")`},
		"no checkpoint":         {[]string{tap}, "", `{"n":2}`, `recorded checkpoint("open")`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := NewPlayer(sample(), Loose, touches)
			var got []string
			for _, call := range c.calls {
				name, args, _ := strings.Cut(call, " ")
				kind := kindCall
				if name == "check" {
					kind, name, args = kindCheck, args, ""
				}
				a, err := p.Next(kind, name, raw(args))
				if err == nil {
					got = append(got, strings.Trim(string(a.Result), `"`))
				} else if !errors.Is(err, ErrDiverged) {
					t.Fatal(err)
				}
			}
			res, _ := p.End(raw(c.returns), nil)
			if strings.Join(got, " ") != c.answers {
				t.Errorf("answers %q", got)
			}
			if res.OK != (c.want == "") || !strings.Contains(res.Diverged+res.Error, c.want) {
				t.Errorf("%+v", res)
			}
		})
	}
}

func TestFollowingWritesDownWhatIsAsked(t *testing.T) {
	t.Parallel()
	p := NewPlayer(sample(), Follow, touches)
	for _, c := range [][3]string{{kindCall, "d.tree", `[9]`}, {kindCheck, "open", ""}, {kindCall, "d.tap", `["new"]`}, {kindCall, "d.tree", `[0]`}, {kindCall, "d.tree", `[0]`}} {
		if _, err := p.Next(c[0], c[1], raw(c[2])); err != nil {
			t.Fatal(err)
		}
	}
	res, made := p.End(raw(`{"n":5}`), nil)
	if !res.OK || res.Calls != 5 || res.Of != 5 || string(made.Returns) != `{"n":5}` || string(made.Calls[0].Args) != `[9]` || string(made.Calls[2].Args) != `["new"]` || string(made.Calls[2].Result) != `null` {
		t.Fatalf("%+v %+v", res, made)
	}
	p = NewPlayer(sample(), Follow, touches)
	if _, err := p.Next(kindCheck, "open", nil); !errors.Is(err, ErrDiverged) {
		t.Fatal(err)
	}
	if res, made := p.End(nil, nil); res.OK || made.Calls != nil {
		t.Fatal("another path was followed")
	}
}

func TestARunThatStoppedBeforeAStep(t *testing.T) {
	t.Parallel()
	take := sample()
	take.Calls, take.StoppedBefore, take.Returns = take.Calls[:3], "d.tap", nil
	p := NewPlayer(take, Loose, touches)
	_, _ = p.Next(kindCheck, "open", nil)
	if _, err := p.Next(kindCall, "d.tap", raw(`[1]`)); !errors.Is(err, ErrEnd) {
		t.Fatal(err)
	}
	if res, _ := p.End(nil, errors.New("stopped")); !res.OK {
		t.Fatalf("%+v", res)
	}
	p = NewPlayer(take, Loose, touches)
	_, _ = p.Next(kindCheck, "open", nil)
	if res, _ := p.End(nil, nil); res.OK || !strings.Contains(res.Diverged, "never came to d.tap") {
		t.Fatalf("%+v", res)
	}
}

func TestAReplayHasToAskForSomething(t *testing.T) {
	t.Parallel()
	take := sample()
	take.Calls, take.StoppedBefore, take.Returns = take.Calls[:1], "d.other", nil
	p := NewPlayer(take, Loose, touches)
	if _, err := p.Next(kindCall, "d.tap", raw(`[1]`)); !errors.Is(err, ErrDiverged) {
		t.Fatal("a run that stopped before one call ended before another")
	}
	take.StoppedBefore, take.Returns = "", raw(`1`)
	p = NewPlayer(take, Loose, touches)
	if res, _ := p.End(raw(`1`), nil); res.OK || len(res.Unused) != 1 || res.Unused[0] != "d.tree" {
		t.Fatalf("%+v", res)
	}
}

func TestSkippedSteps(t *testing.T) {
	t.Parallel()
	take := Take{Ref: "a#b", On: "2026-12-30", Calls: []Call{{Kind: kindSkip, Name: "one", Result: raw(`7`)}, {Kind: kindCheck, Name: "open"}}}
	p := NewPlayer(take, Loose, touches)
	if _, ok := p.Skips("two"); ok {
		t.Fatal("another step was skipped")
	}
	if v, ok := p.Skips("one"); !ok || string(v) != "7" {
		t.Fatal(string(v), ok)
	}
	if _, err := p.Next(kindCheck, "open", nil); err != nil {
		t.Fatal(err)
	}
	if res, _ := p.End(nil, nil); !res.OK {
		t.Fatalf("%+v", res)
	}
	if got := p.Now().Format("2006-01-02"); got != "2026-12-30" {
		t.Fatal(got)
	}
}

func TestParse(t *testing.T) {
	t.Parallel()
	good, err := os.ReadFile("testdata/take.json")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Parse(good); err != nil || got.App.Code != 81500 || len(got.Calls) != 5 {
		t.Fatal(got, err)
	}
	for from, to := range map[string]string{
		`"format": 1`: `"format": 2`, `"ref": "com-greenleaf-example#promos"`: `"ref": "promos"`, `"on": "2026-12-30"`: `"on": "today"`, `"code": 81500`: `"code": 0`,
		`"params": {}`: `"params": []`, `"kind": "check"`: `"kind": "guess"`, `"language": "en"`: `"language": "en", "owner": "x"`, `"args": [0]`: `"args": {"a": 0}`,
		`"calls": [`: `"stoppedBefore": "d.tap\n::error::x", "calls": [`,
	} {
		bad := strings.Replace(string(good), from, to, 1)
		if bad == string(good) {
			t.Fatalf("%s is not in the file", from)
		}
		if _, err := Parse([]byte(bad)); !errors.Is(err, ErrTake) {
			t.Errorf("%s: %v", to, err)
		}
	}
	for _, bad := range []string{"", "{}", string(good) + "{}", strings.Repeat(" ", MaxBytes+1)} {
		if _, err := Parse([]byte(bad)); !errors.Is(err, ErrTake) {
			t.Errorf("%.20q: %v", bad, err)
		}
	}
}

func FuzzParse(f *testing.F) {
	good, err := os.ReadFile("testdata/take.json")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(good)
	f.Fuzz(func(t *testing.T, b []byte) {
		take, err := Parse(b)
		if err != nil {
			return
		}
		again, err := json.Marshal(take)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Parse(again); err != nil && len(again) <= MaxBytes {
			t.Fatal(err)
		}
	})
}
