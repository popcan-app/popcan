package capacity_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/capacity"
)

func TestSemIsFirstComeFirstServed(t *testing.T) {
	m := capacity.NewSem(func() int { return 1 })
	if !m.TryAcquire() || m.TryAcquire() {
		t.Fatal("one holder")
	}
	order := make(chan int, 3)
	for i := range 3 {
		go func() {
			if m.Acquire(t.Context()) == nil {
				order <- i
			}
		}()
		waitFor(t, func() bool { return m.Waiting() == i+1 })
	}
	for want := range 3 {
		m.Release()
		select {
		case got := <-order:
			if got != want {
				t.Fatalf("%d went in before %d", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("nobody went in")
		}
	}
}

func TestSemTryAcquireNeverJumpsTheQueue(t *testing.T) {
	var limit atomic.Int32
	limit.Store(1)
	m := capacity.NewSem(func() int { return int(limit.Load()) })
	m.TryAcquire()
	go func() { _ = m.Acquire(t.Context()) }()
	waitFor(t, func() bool { return m.Waiting() == 1 })
	limit.Store(2)
	if m.TryAcquire() {
		t.Fatal("jumped the queue")
	}
	m.Wake()
	if m.InUse() != 2 || m.Waiting() != 0 {
		t.Fatalf("%d %d", m.InUse(), m.Waiting())
	}
}

func TestSemALowerLimitLetsNobodyInUntilEnoughLeft(t *testing.T) {
	var limit atomic.Int32
	limit.Store(3)
	m := capacity.NewSem(func() int { return int(limit.Load()) })
	for range 3 {
		m.TryAcquire()
	}
	limit.Store(1)
	in := make(chan struct{})
	go func() {
		if m.Acquire(t.Context()) == nil {
			close(in)
		}
	}()
	waitFor(t, func() bool { return m.Waiting() == 1 })
	m.Release()
	m.Release()
	select {
	case <-in:
		t.Fatal("went in above the limit")
	case <-time.After(50 * time.Millisecond):
	}
	m.Release()
	<-in
	if m.InUse() != 1 {
		t.Fatal(m.InUse())
	}
}

func TestSemAWaiterThatGivesUpLeavesNoUnitBehind(t *testing.T) {
	m := capacity.NewSem(func() int { return 1 })
	m.TryAcquire()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error)
	go func() { done <- m.Acquire(ctx) }()
	waitFor(t, func() bool { return m.Waiting() == 1 })
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	m.Release()
	if m.InUse() != 0 || m.Waiting() != 0 || !m.TryAcquire() {
		t.Fatalf("%d %d", m.InUse(), m.Waiting())
	}
}

func TestSemUnderLoadNeverExceedsTheLimit(t *testing.T) {
	m := capacity.NewSem(func() int { return 2 })
	var in, most atomic.Int32
	done := make(chan struct{})
	for range 20 {
		go func() {
			defer func() { done <- struct{}{} }()
			for range 50 {
				ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
				err := m.Acquire(ctx)
				cancel()
				if err != nil {
					continue
				}
				n := in.Add(1)
				for {
					old := most.Load()
					if n <= old || most.CompareAndSwap(old, n) {
						break
					}
				}
				in.Add(-1)
				m.Release()
			}
		}()
	}
	for range 20 {
		<-done
	}
	if most.Load() > 2 || m.InUse() != 0 || m.Waiting() != 0 {
		t.Fatalf("%d %d %d", most.Load(), m.InUse(), m.Waiting())
	}
}
