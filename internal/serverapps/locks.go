package serverapps

import (
	"context"
	"sync"
)

// locks are named places for one each.
type locks struct {
	mu  sync.Mutex
	all map[string]chan struct{}
}

func (l *locks) of(name string) chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	c := l.all[name]
	if c == nil {
		if l.all == nil {
			l.all = map[string]chan struct{}{}
		}
		c = make(chan struct{}, 1)
		l.all[name] = c
	}
	return c
}

func (l *locks) take(ctx context.Context, name string) (leave func(), err error) {
	c := l.of(name)
	select {
	case c <- struct{}{}:
		return func() { <-c }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (l *locks) try(name string) (leave func(), ok bool) {
	c := l.of(name)
	select {
	case c <- struct{}{}:
		return func() { <-c }, true
	default:
		return nil, false
	}
}
