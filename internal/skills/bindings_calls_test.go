package skills

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
)

type ownersCalls struct{ by []CommCaller }

func (f *ownersCalls) List(_ context.Context, c CommCaller, _ string, _ int) ([]PhoneCall, error) {
	f.by = append(f.by, c)
	if !c.Owner {
		return nil, ErrCommDenied
	}
	return make([]PhoneCall, 90), nil
}

func (f *ownersCalls) Transcript(_ context.Context, c CommCaller, id string, _ int) (CallText, error) {
	f.by = append(f.by, c)
	if id != "tc_a" {
		return CallText{}, ErrCommNotFound
	}
	return CallText{Call: id, State: "done"}, nil
}

func TestCallsModule(t *testing.T) {
	t.Parallel()
	if !ValidNeed("calls") || NeedScope("calls") != "numbers.read" {
		t.Fatal("the need calls opens more or less than the call list did")
	}
	f := &ownersCalls{}
	m := callsModule(f, "demo")
	for name, fn := range m {
		if fn.Need != "calls" || fn.Mutates {
			t.Error(name, fn.Need)
		}
	}
	owner := withRun(t.Context(), Caller{Kind: "owner"}, nil, "", 0)
	if _, err := m["list"].Call(t.Context(), nil); !errors.Is(err, scripthost.ErrCapability) || f.by[0].Owner {
		t.Fatal("a run of nobody read calls", err)
	}
	if got, err := m["list"].Call(owner, []any{map[string]any{"limit": 5}}); err != nil || len(got.([]PhoneCall)) != 5 {
		t.Fatal(got, err)
	}
	for _, bad := range [][]any{{map[string]any{"limit": 51}}, {map[string]any{"query": strings.Repeat("a", 101)}}, {"x"}} {
		if _, err := m["list"].Call(owner, bad); err == nil {
			t.Error(bad)
		}
	}
	for _, bad := range [][]any{nil, {strings.Repeat("a", 65)}, {"tc_a", map[string]any{"from": -1}}, {"tc_b"}} {
		if _, err := m["transcript"].Call(owner, bad); err == nil {
			t.Error(bad)
		}
	}
	if _, err := callsModule(nil, "demo")["list"].Call(owner, nil); !errors.Is(err, scripthost.ErrScript) {
		t.Fatal(err)
	}
}

func TestCallsInTests(t *testing.T) {
	t.Parallel()
	m := testCallsModule(scripthost.Files{"fixtures/calls.json": `[{"id":"tc_1","peer":"+15550142","name":"Mira","parts":[{"side":"them","from":0,"to":2,"text":"The plumber comes"},{"side":"you","from":3,"to":4,"text":"Good"}]},{"id":"tc_2","peer":"+15550777"}]`})
	if got, err := m["list"].Call(t.Context(), []any{map[string]any{"query": "PLUMBER"}}); err != nil || len(got.([]PhoneCall)) != 1 {
		t.Fatal(got, err)
	}
	got, err := m["transcript"].Call(t.Context(), []any{"tc_1", map[string]any{"from": 1}})
	if err != nil || len(got.(CallText).Parts) != 1 || got.(CallText).State != "done" {
		t.Fatal(got, err)
	}
	if got, err := testCallsModule(scripthost.Files{"fixtures/calls.json": "{"})["list"].Call(t.Context(), nil); err != nil || len(got.([]PhoneCall)) != 0 {
		t.Fatal(got, err)
	}
}
