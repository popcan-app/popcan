package runs_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

type waitingSkills struct{}

func (waitingSkills) Call(_ context.Context, _ skills.Caller, ref string, _ json.RawMessage, h skills.Hooks) (json.RawMessage, error) {
	h.Step("step s3cret")
	h.Log(scripthost.Line{Level: "info", Text: "log s3cret"})
	switch ref {
	case "demo#wait":
		return nil, skills.ErrWaiting
	case "demo#fail":
		return nil, errors.New("error s3cret")
	}
	return json.RawMessage(`{"got":"s3cret"}`), nil
}

func TestWaitingRuns(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := runs.New(st.Q, waitingSkills{}, func() time.Time { return time.Unix(1000, 0) }, runs.Config{Workers: 1, Hide: func(b []byte) []byte { return bytes.ReplaceAll(b, []byte("s3cret"), []byte("[secret]")) }})
	svc.Start(ctx)
	t.Cleanup(func() { _ = svc.Close() })
	run := func(ref string) runs.SkillRun {
		t.Helper()
		r, err := svc.Submit(ctx, runs.Request{Ref: ref, Caller: skills.Caller{Kind: "owner"}})
		if err == nil {
			r, err = svc.Wait(ctx, r.ID, 5*time.Second)
		}
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := json.Marshal(r); bytes.Contains(b, []byte("s3cret")) {
			t.Fatalf("kept as it was: %s", b)
		}
		return r
	}
	run("demo#ok")
	run("demo#fail")
	var told atomic.Int32
	svc.OnFinish(func(runs.SkillRun) { told.Add(1) })

	a := run("demo#wait")
	if a.Status != runs.StatusWaiting || a.Error != "" || len(a.Result) != 0 {
		t.Fatalf("%+v", a)
	}
	if h := svc.Health(ctx, []string{"demo#wait"}); len(h) != 0 {
		t.Fatalf("a waiting run says how the skill does: %+v", h)
	}
	if l := svc.Waiting(ctx); len(l) != 1 || l[0].ID != a.ID {
		t.Fatalf("%+v", l)
	}
	for end := time.Now().Add(10 * time.Second); told.Load() != 1; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("nobody was told that the run waits")
		}
	}
	if got, err := svc.Settle(ctx, a.ID, runs.StatusContinued, "", "run_next"); err != nil || got.ContinuedAs != "run_next" || told.Load() != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := svc.Settle(ctx, a.ID, runs.StatusFailed, "late", ""); !errors.Is(err, runs.ErrNotFound) {
		t.Fatal("a run was settled twice")
	}
	b := run("demo#wait")
	if got, err := svc.Cancel(ctx, b.ID); err != nil || got.Status != runs.StatusCancelled {
		t.Fatalf("%+v %v", got, err)
	}
	if l := svc.Waiting(ctx); len(l) != 0 {
		t.Fatalf("%+v", l)
	}
}
