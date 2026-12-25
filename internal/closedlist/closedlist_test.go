package closedlist

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
	"github.com/popcan-app/popcan/internal/toolbox"
)

type world struct {
	now       time.Time
	authorize error
	submitted []runs.Request
	kept      map[string]runs.SkillRun
	ready     []string
	fixed     map[string]json.RawMessage
	full      bool
	params    string
}

func (w *world) Authorize(_ context.Context, c skills.Caller, slug, name string) (skills.Grant, error) {
	if _, ok := c.List[slug+"#"+name]; !ok || len(c.List) != 1 || c.Allow("codes") {
		return skills.Grant{}, errors.New("the list did not come along")
	}
	g := skills.Grant{}
	g.Function.Params = json.RawMessage(w.params)
	return g, w.authorize
}

func (w *world) Submit(_ context.Context, r runs.Request) (runs.SkillRun, error) {
	if w.full {
		return runs.SkillRun{}, runs.ErrQueueFull
	}
	w.submitted = append(w.submitted, r)
	out := runs.SkillRun{ID: "run_new", Status: runs.StatusDone, CallerKind: r.Caller.Kind, CallerID: r.Caller.ID, Result: r.Params}
	w.kept[out.ID] = out
	return out, nil
}

func (w *world) Get(_ context.Context, id string) (runs.SkillRun, error) {
	r, ok := w.kept[id]
	if !ok {
		return r, runs.ErrNotFound
	}
	return r, nil
}

func (w *world) Wait(ctx context.Context, id string, _ time.Duration) (runs.SkillRun, error) {
	return w.Get(ctx, id)
}

func (w *world) CallReady(_ context.Context, c toolbox.Caller, name string, args json.RawMessage) (toolbox.Result, error) {
	w.ready, w.fixed = append(w.ready, name+string(args)), c.Fixed
	return toolbox.Result{Text: `{"events":[]}`}, nil
}

func open(t *testing.T) (*Service, *world, Caller) {
	t.Helper()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	w := &world{now: time.Unix(1_800_000_000, 0), kept: map[string]runs.SkillRun{}, params: `{"type":"object","properties":{"q":{"type":"string"},"branch":{"type":"string"}}}`}
	s := New(Deps{Functions: w, Runs: w, Ready: w, Days: Counted{Q: st.Q}, Now: func() time.Time { return w.now }, Wait: time.Millisecond})
	object := json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}},"required":["q"]}`)
	return s, w, Caller{Kind: skills.CallerService, ID: "svk_a", Label: "Library (Claude)", List: "svc_1", Limits: Limits{PerMinute: 100, PerDay: 100}, Tools: []Tool{
		{Name: "search", Function: "library#search", Input: object, Fixed: map[string]json.RawMessage{"branch": json.RawMessage(`"North"`)}, Rights: skills.FunctionRights{Needs: []string{"net"}}},
		{Name: "again", Function: "library#search", Input: object},
		{Name: "list", Function: "library#list", Wrapped: true, Input: json.RawMessage(`{"type":"object","properties":{"params":{"type":"array"}},"required":["params"],"additionalProperties":false}`)},
		{Name: "work", Ready: "calendar_list", Input: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`), Fixed: map[string]json.RawMessage{"calendar": json.RawMessage(`"Work"`)}},
	}}
}

func TestOnlyWhatIsOnTheListIsCalled(t *testing.T) {
	t.Parallel()
	s, w, c := open(t)
	a, err := s.Call(t.Context(), c, "search", json.RawMessage(`{"q":"tides"}`))
	if err != nil || a.Status != runs.StatusDone || string(a.Result) != `{"branch":"North","q":"tides"}` {
		t.Fatalf("%+v %v", a, err)
	}
	r := w.submitted[0]
	if r.ForTask != "svc_1" || r.Caller.Kind != skills.CallerService || r.Caller.ID != "svk_a" || r.CallerLabel != c.Label || r.Draft || r.Confirmed != "" {
		t.Fatalf("%+v", r)
	}
	if a, err = s.Call(t.Context(), c, "list", json.RawMessage(`{"params":[1]}`)); err != nil || string(a.Result) != `[1]` {
		t.Fatalf("%+v %v", a, err)
	}
	if a, err = s.Call(t.Context(), c, "work", nil); err != nil || string(a.Result) != `{"events":[]}` || w.ready[0] != `calendar_list{"calendar":"Work"}` || string(w.fixed["calendar"]) != `"Work"` {
		t.Fatalf("%+v %v %v", a, err, w.ready)
	}
	for name, tc := range map[string]struct {
		tool, args string
		err        error
	}{
		"another tool":            {"calendar_list", `{}`, ErrUnknownTool},
		"a function by its ref":   {"library#search", `{"q":"x"}`, ErrUnknownTool},
		"no arguments":            {"search", ``, ErrArgs},
		"not JSON":                {"search", `{"q":`, ErrArgs},
		"a list":                  {"search", `[]`, ErrArgs},
		"the fixed one":           {"search", `{"q":"x","branch":"South"}`, ErrArgs},
		"the fixed one, ready":    {"work", `{"calendar":"Private"}`, ErrArgs},
		"the fixed one, in caps":  {"work", `{"Calendar":"Private"}`, ErrArgs},
		"more than fits":          {"search", `{"q":"` + string(make([]byte, MaxArgsBytes)) + `"}`, ErrArgs},
		"the fixed one, repeated": {"search", `{"q":"x","branch":"North"}`, ErrArgs},
	} {
		n := len(w.submitted) + len(w.ready)
		if _, err := s.Call(t.Context(), c, tc.tool, json.RawMessage(tc.args)); !errors.Is(err, tc.err) {
			t.Errorf("%s: %v", name, err)
		}
		if len(w.submitted)+len(w.ready) != n {
			t.Errorf("%s: something ran", name)
		}
	}
}

func TestOnlyCallersFromOutsideComeInHere(t *testing.T) {
	t.Parallel()
	s, w, c := open(t)
	for _, bad := range []func(*Caller){func(c *Caller) { c.Kind = "owner" }, func(c *Caller) { c.Kind = "" }, func(c *Caller) { c.ID = "" }, func(c *Caller) { c.List = "" }, func(c *Caller) { c.Tools = nil }} {
		x := c
		bad(&x)
		if _, err := s.Call(t.Context(), x, "search", json.RawMessage(`{"q":"x"}`)); !errors.Is(err, ErrUnknownTool) {
			t.Errorf("%+v: %v", x, err)
		}
	}
	if len(w.submitted) != 0 {
		t.Fatal(w.submitted)
	}
}

func TestAChangedFunctionWaitsForTheOwner(t *testing.T) {
	t.Parallel()
	s, w, c := open(t)
	c.Limits.PerDay = 1
	for _, e := range []error{skills.ErrNotApproved, skills.ErrNewRights, skills.ErrDenied, skills.ErrNotFound} {
		w.authorize = e
		if _, err := s.Call(t.Context(), c, "search", json.RawMessage(`{"q":"x"}`)); !errors.Is(err, ErrOwner) {
			t.Errorf("%v: %v", e, err)
		}
	}
	w.authorize = nil
	if _, err := s.Call(t.Context(), c, "search", json.RawMessage(`{"q":"x"}`)); err != nil {
		t.Fatal("refused calls counted against the day:", err)
	}
}

func TestAFunctionThatLostItsFixedArgumentWaitsForTheOwner(t *testing.T) {
	t.Parallel()
	s, w, c := open(t)
	args := json.RawMessage(`{"q":"x","location":"South"}`)
	for _, params := range []string{`{"type":"object","properties":{"q":{"type":"string"},"location":{"type":"string"}}}`, `{"type":"object","properties":{"branch":{"type":"integer"}}}`, `{"type":"array"}`} {
		w.params = params
		if _, err := s.Call(t.Context(), c, "search", args); !errors.Is(err, ErrOwner) || len(w.submitted) != 0 {
			t.Errorf("%s: %v", params, err)
		}
	}
	if _, err := s.Call(t.Context(), c, "again", json.RawMessage(`{"q":"x"}`)); err != nil {
		t.Fatal(err)
	}
}

func TestLimitsHoldForAllCallersOfAList(t *testing.T) {
	t.Parallel()
	s, w, c := open(t)
	c.Limits = Limits{PerMinute: 2, PerDay: 3}
	other := c
	other.ID = "svk_b"
	args := json.RawMessage(`{"q":"x"}`)
	call := func(c Caller) error { _, err := s.Call(t.Context(), c, "search", args); return err }
	if err := errors.Join(call(c), call(other)); err != nil {
		t.Fatal(err)
	}
	if err := call(c); !errors.Is(err, ErrTooFast) {
		t.Fatal(err)
	}
	if _, err := s.Wait(t.Context(), c, "run_new", 0); !errors.Is(err, ErrTooFast) {
		t.Fatal(err)
	}
	third := c
	third.List = "svc_2"
	if err := call(third); err != nil {
		t.Fatal("another list pays for it:", err)
	}
	w.now = w.now.Add(time.Minute)
	if err := call(other); err != nil {
		t.Fatal(err)
	}
	if err := call(other); !errors.Is(err, ErrDayFull) {
		t.Fatal(err)
	}
	w.now = w.now.Add(24 * time.Hour)
	w.full = true
	if err := call(c); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
}

func TestACallThatFoundTheQueueFullDoesNotCountForTheDay(t *testing.T) {
	t.Parallel()
	s, w, c := open(t)
	c.Limits = Limits{PerMinute: 100, PerDay: 2}
	args := json.RawMessage(`{"q":"x"}`)
	w.full = true
	for range 5 {
		if _, err := s.Call(t.Context(), c, "search", args); !errors.Is(err, ErrBusy) {
			t.Fatal(err)
		}
	}
	w.full = false
	for i, want := range []error{nil, nil, ErrDayFull} {
		if _, err := s.Call(t.Context(), c, "search", args); !errors.Is(err, want) {
			t.Fatalf("call %d: %v", i, err)
		}
	}
}

func TestARunIsItsCallersAlone(t *testing.T) {
	t.Parallel()
	s, w, c := open(t)
	own := func(id, status, next string) {
		w.kept[id] = runs.SkillRun{ID: id, Status: status, ContinuedAs: next, CallerKind: c.Kind, CallerID: c.ID, Result: json.RawMessage(`1`), Error: "why", Work: "wrk_1", Steps: []runs.RunStep{{Label: "private"}}}
	}
	own("run_1", runs.StatusContinued, "run_2")
	own("run_2", runs.StatusDone, "")
	own("run_3", runs.StatusWaiting, "")
	own("run_4", runs.StatusContinued, "run_4")
	w.kept["run_x"] = runs.SkillRun{ID: "run_x", Status: runs.StatusDone, CallerKind: c.Kind, CallerID: "svk_b"}
	w.kept["run_t"] = runs.SkillRun{ID: "run_t", Status: runs.StatusDone, CallerKind: "token", CallerID: c.ID}
	if a, err := s.Wait(t.Context(), c, "run_1", 0); err != nil || a.Run != "run_2" || a.Status != runs.StatusDone {
		t.Fatalf("%+v %v", a, err)
	}
	if a, err := s.Wait(t.Context(), c, "run_3", time.Hour); err != nil || a.Status != runs.StatusWaiting {
		t.Fatalf("%+v %v", a, err)
	}
	if _, err := s.Wait(t.Context(), c, "run_4", time.Hour); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"run_x", "run_t", "run_none", ""} {
		if _, err := s.Wait(t.Context(), c, id, 0); !errors.Is(err, ErrNoRun) {
			t.Errorf("%q: %v", id, err)
		}
	}
}
