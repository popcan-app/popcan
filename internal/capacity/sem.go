package capacity

import (
	"container/list"
	"context"
	"sync"
)

// Sem lets at most limit() holders in, first come first served. A smaller limit lets nobody new in until enough have left;
// a larger one lets waiters in at the next Wake or Release.
type Sem struct {
	limit   func() int
	mu      sync.Mutex
	used    int
	waiting list.List
}

func NewSem(limit func() int) *Sem { return &Sem{limit: limit} }

func (m *Sem) Acquire(ctx context.Context) error {
	m.mu.Lock()
	if m.used < m.limit() && m.waiting.Len() == 0 {
		m.used++
		m.mu.Unlock()
		return nil
	}
	ch := make(chan struct{})
	e := m.waiting.PushBack(ch)
	m.mu.Unlock()
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	select {
	case <-ch:
		m.used--
	default:
		m.waiting.Remove(e)
	}
	m.grant()
	return ctx.Err()
}

func (m *Sem) TryAcquire() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.used < m.limit() && m.waiting.Len() == 0 {
		m.used++
		return true
	}
	return false
}

func (m *Sem) Release() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.used > 0 {
		m.used--
	}
	m.grant()
}

// Wake lets waiters in after the limit grew.
func (m *Sem) Wake() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.grant()
}

func (m *Sem) InUse() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.used
}

func (m *Sem) Waiting() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.waiting.Len()
}

func (m *Sem) grant() {
	for m.used < m.limit() {
		e := m.waiting.Front()
		if e == nil {
			return
		}
		m.waiting.Remove(e)
		m.used++
		close(e.Value.(chan struct{}))
	}
}
