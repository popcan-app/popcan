package runs_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

type quick struct{}

func (quick) Call(context.Context, skills.Caller, string, json.RawMessage, skills.Hooks) (json.RawMessage, error) {
	return json.RawMessage(`1`), nil
}

func TestVisitorsPushNoRunOfTheOwnerOutAndLeaveNoText(t *testing.T) {
	t.Parallel()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := runs.New(st.Q, quick{}, time.Now, runs.Config{Workers: 1, Keep: 3})
	svc.Start(t.Context())
	t.Cleanup(func() { _ = svc.Close() })
	run := func(c skills.Caller, ref string) string {
		r, err := svc.Submit(t.Context(), runs.Request{Ref: ref, Caller: c, Params: json.RawMessage(`{"name":"typed by a stranger"}`)})
		if err != nil || r.FromVisitors != (c.Kind == skills.CallerVisitor) {
			t.Fatalf("%+v %v", r, err)
		}
		if r, err = svc.Wait(t.Context(), r.ID, 10*time.Second); err != nil || r.Status != runs.StatusDone {
			t.Fatalf("%+v %v", r, err)
		}
		return r.ID
	}
	own := run(skills.Caller{Kind: "owner"}, "shop#go")
	last := ""
	for range runs.KeepVisitors + 5 {
		last = run(skills.Caller{Kind: skills.CallerVisitor, ID: "v_1"}, "public/poll#vote")
	}
	if r, err := svc.Get(t.Context(), own); err != nil || r.FromVisitors {
		t.Fatalf("the owner's run is gone or marked: %+v %v", r, err)
	}
	if r, err := svc.Get(t.Context(), last); err != nil || !r.FromVisitors {
		t.Fatalf("a visitor's run is not marked: %+v %v", r, err)
	}
	if r, err := st.Q.GetRun(t.Context(), last); err != nil || strings.Contains(r.Params, "stranger") {
		t.Fatalf("%q %v", r.Params, err)
	}
	if err := st.Q.PruneVisitorRuns(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Q.GetRun(t.Context(), last); err == nil {
		t.Fatal("a visitor's run stays")
	}
	if _, err := svc.Get(t.Context(), own); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Submit(t.Context(), runs.Request{Ref: "public/poll#vote", Caller: skills.Caller{Kind: "token", ID: "t"}}); err == nil {
		t.Fatal("somebody else may call a page's function")
	}
}

func TestRunsOfOneSecondPushOutTheOldestOnly(t *testing.T) {
	t.Parallel()
	st, err := store.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	at := time.Unix(1_800_000_000, 0)
	svc := runs.New(st.Q, quick{}, func() time.Time { return at }, runs.Config{Workers: 1, Keep: 10})
	svc.Start(t.Context())
	t.Cleanup(func() { _ = svc.Close() })
	ids := []string{}
	for range 30 {
		r, err := svc.Submit(t.Context(), runs.Request{Ref: "shop#go", Caller: skills.Caller{Kind: "owner"}})
		if err != nil {
			t.Fatal(err)
		}
		if r, err = svc.Wait(t.Context(), r.ID, 10*time.Second); err != nil || r.Status != runs.StatusDone {
			t.Fatalf("a run is gone as soon as it is done: %+v %v", r, err)
		}
		ids = append(ids, r.ID)
	}
	for i, id := range ids {
		if _, err := svc.Get(t.Context(), id); (err == nil) != (i >= 20) {
			t.Fatalf("run %d of 30, 10 kept: %v", i, err)
		}
	}
}
