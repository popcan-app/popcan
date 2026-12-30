package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/browsersessions"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/work"
)

func waitApp() (*App, chan string) {
	sm := slots.NewManager(nil, time.Now)
	sm.DisplaysPresent([]int{0})
	told := make(chan string, 16)
	a := &App{Slots: sm, Works: work.New(work.Options{Slots: sm, Waits: func(chat string) { told <- chat }})}
	a.Sessions = browsersessions.New(browsersessions.Options{Now: time.Now})
	return a, told
}

func takeMain(ctx context.Context, a *App, wait time.Duration) error {
	w, _ := work.From(ctx)
	return a.Works.Acquire(ctx, w, work.Need{DisplaySet: true, Apps: []string{"com.example.app"}, Keys: []string{"line:1"}}, wait)
}

func TestAMessageAfterTheLastTouchGivesThatChatTheScreen(t *testing.T) {
	t.Parallel()
	a, _ := waitApp()
	a.Slots.OwnerActivity()
	task, endTask := a.chatWork(t.Context(), agent.Chat{ID: "chat_task", Source: agent.SourceTask})
	var q *work.Queued
	if err := takeMain(task, a, 0); !errors.As(err, &q) {
		t.Fatalf("a task took the screen from the owner: %v", err)
	}
	endTask()
	time.Sleep(time.Millisecond)
	turn, end := a.chatWork(t.Context(), agent.Chat{ID: "chat_1", Asked: time.Now()})
	defer end()
	if err := takeMain(turn, a, 0); err != nil {
		t.Fatal(err)
	}
	w, _ := work.From(turn)
	a.Works.End(w)
	w, err := a.Works.Renew(turn)
	if err != nil {
		t.Fatal(err)
	}
	if err := takeMain(turn, a, 0); err != nil {
		t.Fatalf("a renewed work forgot the message: %v", err)
	}
	a.Works.Release(w)
	time.Sleep(time.Millisecond)
	a.Slots.OwnerActivity()
	if err := takeMain(turn, a, 0); !errors.As(err, &q) {
		t.Fatalf("a new touch does not count: %v", err)
	}
}

func TestTheOwnerHandsTheScreenToAWaitingChat(t *testing.T) {
	t.Parallel()
	for _, pinned := range []bool{false, true} {
		a, told := waitApp()
		a.Slots.OwnerActivity()
		a.Slots.PinOwner(pinned)
		turn, end := a.chatWork(t.Context(), agent.Chat{ID: "chat_1"})
		if a.screenWait("chat_1") != nil || a.Works.Give("chat_1") == nil {
			t.Fatal("a chat that asked for nothing waits")
		}
		got := make(chan error, 1)
		go func() { got <- takeMain(turn, a, time.Minute) }()
		if <-told != "chat_1" {
			t.Fatal("another chat was told")
		}
		if s := a.screenWait("chat_1"); s == nil || s.Kept != pinned || (s.Until == 0) != pinned {
			t.Fatalf("pinned %v: %+v", pinned, s)
		}
		if a.Works.Give("chat_2") == nil {
			t.Fatal("handed to a chat that is not there")
		}
		if err := a.Works.Give("chat_1"); err != nil {
			t.Fatal(err)
		}
		if err := <-got; err != nil {
			t.Fatal(err)
		}
		if <-told; a.screenWait("chat_1") != nil {
			t.Fatal("the chat still waits")
		}
		end()
	}
}

func TestStoppingATurnReleasesEverythingAtOnce(t *testing.T) {
	t.Parallel()
	a, _ := waitApp()
	ctx, stop := context.WithCancel(t.Context())
	turn, end := a.chatWork(ctx, agent.Chat{ID: "chat_1"})
	if err := takeMain(turn, a, time.Second); err != nil {
		t.Fatal(err)
	}
	w, _ := work.From(turn)
	if _, ok := a.Works.Borrow(w); !ok {
		t.Fatal("a run cannot join the turn")
	}
	other, endOther := a.chatWork(t.Context(), agent.Chat{ID: "chat_2"})
	defer endOther()
	got := make(chan error, 1)
	go func() { got <- takeMain(other, a, 10*time.Second) }()
	stop()
	if err := <-got; err != nil {
		t.Fatalf("a tool or a run of the stopped turn keeps the phone: %v", err)
	}
	if v := a.Works.View(w); !w.Ended() || len(v.Leases)+len(v.Named) != 0 {
		t.Fatalf("%+v", v)
	}
	if _, err := a.Works.Renew(turn); !errors.Is(err, context.Canceled) {
		t.Fatalf("a stopped turn began a new work: %v", err)
	}
	end()
	if n := len(a.Works.List()); n != 1 {
		t.Fatalf("%d works", n)
	}
}

func TestStoppingATurnThatWaitsLeavesTheQueue(t *testing.T) {
	t.Parallel()
	a, told := waitApp()
	a.Slots.PinOwner(true)
	ctx, stop := context.WithCancel(t.Context())
	turn, end := a.chatWork(ctx, agent.Chat{ID: "chat_1"})
	got := make(chan error, 1)
	go func() { got <- takeMain(turn, a, time.Minute) }()
	<-told
	stop()
	if err := <-got; err == nil {
		t.Fatal("granted")
	}
	end()
	if s := a.Slots.Snapshot(); len(s.Queue)+len(s.Leases)+len(a.Works.List()) != 0 {
		t.Fatalf("%+v", s)
	}
}

func TestARunSaysThatItWaitedForTheOwner(t *testing.T) {
	t.Parallel()
	a, _ := waitApp()
	a.Slots.PinOwner(true)
	turn, end := a.chatWork(t.Context(), agent.Chat{ID: "chat_1"})
	defer end()
	var q *work.Queued
	if err := takeMain(turn, a, 0); !errors.As(err, &q) {
		t.Fatal(err)
	}
	if got := runs.QueueTimeout(0, q).Error(); !errors.Is(runs.QueueTimeout(0, q), runs.ErrQueueWait) || q.Reason == "" || len(got) < len(q.Reason)+len(q.Next) {
		t.Fatal(got)
	}
}
