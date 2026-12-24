package runs_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/store"
)

type busyStorage struct {
	db   *sql.DB
	on   chan struct{}
	held chan *sql.Conn
}

func (b busyStorage) Call(ctx context.Context, _ skills.Caller, _ string, _ json.RawMessage, _ skills.Hooks) (json.RawMessage, error) {
	<-b.on
	c, err := b.db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	b.held <- c
	return nil, skills.ErrWaiting
}

// aboutToWait is a run whose skill already waits for the owner while the only connection of the store is taken.
func aboutToWait(t *testing.T) (*runs.Service, string, func()) {
	t.Helper()
	ctx := t.Context()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	busy := busyStorage{st.DB, make(chan struct{}), make(chan *sql.Conn, 1)}
	svc := runs.New(st.Q, busy, time.Now, runs.Config{Workers: 1})
	svc.Start(ctx)
	t.Cleanup(func() { _ = svc.Close() })
	r, err := svc.Submit(ctx, runs.Request{Ref: "demo#wait", Caller: skills.Caller{Kind: "owner"}})
	if err != nil {
		t.Fatal(err)
	}
	before := st.DB.Stats().WaitCount
	close(busy.on)
	only := <-busy.held
	free := sync.OnceFunc(func() { _ = only.Close() })
	t.Cleanup(free)
	for end := time.Now().Add(20 * time.Second); st.DB.Stats().WaitCount == before; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the run was not written")
		}
	}
	return svc, r.ID, free
}

func TestARunWaitsOnlyOnceItCanBeSettled(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, id, free := aboutToWait(t)
	got, err := svc.Get(ctx, id)
	free()
	if err != nil || got.Status != runs.StatusRunning || got.FinishedAt != 0 {
		t.Fatalf("the run waits for an answer before it can take one: %s %v", got.Status, err)
	}
	if got, err := svc.Wait(ctx, id, 20*time.Second); err != nil || got.Status != runs.StatusWaiting {
		t.Fatal(got.Status, err)
	}
	if _, err := svc.Settle(ctx, id, runs.StatusFailed, "no", ""); err != nil {
		t.Fatal(err)
	}
}

func TestARunAboutToWaitIsCancelled(t *testing.T) {
	t.Parallel()
	svc, id, free := aboutToWait(t)
	time.AfterFunc(50*time.Millisecond, free)
	if got, err := svc.Cancel(t.Context(), id); err != nil || got.Status != runs.StatusCancelled {
		t.Fatalf("cancelled: %s %v", got.Status, err)
	}
	if got, err := svc.Wait(t.Context(), id, 20*time.Second); err != nil || got.Status != runs.StatusCancelled {
		t.Fatalf("later: %s %v", got.Status, err)
	}
}

func TestASettledRunIsToldAfterItsWaiting(t *testing.T) {
	t.Parallel()
	svc, id, free := aboutToWait(t)
	telling, goOn, told := make(chan struct{}), make(chan struct{}), make(chan string, 2)
	svc.OnFinish(func(r runs.SkillRun) {
		if r.Status == runs.StatusWaiting {
			close(telling)
			<-goOn
		}
		told <- r.Status
	})
	free()
	<-telling
	_, err := svc.Settle(t.Context(), id, runs.StatusFailed, "no", "")
	close(goOn)
	if err != nil {
		t.Fatal(err)
	}
	if first, second := <-told, <-told; first != runs.StatusWaiting || second != runs.StatusFailed {
		t.Fatalf("told %s, then %s", first, second)
	}
}
