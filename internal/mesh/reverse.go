package mesh

import (
	"context"
	"net"
	"sync"
	"time"

	"github.com/popcan-app/contracts/relay"
)

const (
	maxIdlePerServer = 4
	maxIdleAll       = 64
	spareConns       = 2
	attachedFor      = 2 * time.Minute
	firstRetry       = time.Second
	lastRetry        = time.Minute
	takeMarker       = 1
)

type idle struct {
	c       net.Conn
	stopped chan struct{}
}

type pool struct {
	now func() time.Time

	mu     sync.Mutex
	idle   map[relay.EndpointID][]*idle
	seen   map[relay.EndpointID]time.Time
	wake   chan struct{}
	total  int
	closed bool
}

func newPool(now func() time.Time) *pool {
	return &pool{now: now, idle: map[relay.EndpointID][]*idle{}, seen: map[relay.EndpointID]time.Time{}, wake: make(chan struct{})}
}

func (p *pool) offer(c net.Conn, key relay.EndpointID) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || len(p.idle[key]) >= maxIdlePerServer || p.total >= maxIdleAll {
		return false
	}
	it := &idle{c: c, stopped: make(chan struct{})}
	p.idle[key] = append(p.idle[key], it)
	p.seen[key] = p.now()
	p.total++
	close(p.wake)
	p.wake = make(chan struct{})
	go p.watch(key, it)
	return true
}

func (p *pool) watch(key relay.EndpointID, it *idle) {
	var b [1]byte
	_, _ = it.c.Read(b[:])
	close(it.stopped)
	if p.remove(key, it) {
		_ = it.c.Close()
	}
}

func (p *pool) remove(key relay.EndpointID, it *idle) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	list := p.idle[key]
	for i, x := range list {
		if x == it {
			p.idle[key] = append(list[:i:i], list[i+1:]...)
			if len(p.idle[key]) == 0 {
				delete(p.idle, key)
			}
			p.total--
			return true
		}
	}
	return false
}

func (p *pool) pop(key relay.EndpointID) (*idle, <-chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	list := p.idle[key]
	if len(list) == 0 {
		return nil, p.wake
	}
	it := list[len(list)-1]
	p.idle[key] = list[:len(list)-1]
	if len(p.idle[key]) == 0 {
		delete(p.idle, key)
	}
	p.total--
	return it, nil
}

func (p *pool) take(ctx context.Context, key relay.EndpointID) (net.Conn, bool) {
	for {
		it, wake := p.pop(key)
		if it == nil {
			select {
			case <-wake:
				continue
			case <-ctx.Done():
				return nil, false
			}
		}
		_ = it.c.SetReadDeadline(time.Unix(1, 0))
		<-it.stopped
		_ = it.c.SetDeadline(time.Time{})
		if _, err := it.c.Write([]byte{takeMarker}); err != nil {
			_ = it.c.Close()
			continue
		}
		return it.c, true
	}
}

func (p *pool) attached(key relay.EndpointID) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return false
	}
	return len(p.idle[key]) > 0 || p.now().Sub(p.seen[key]) < attachedFor
}

func (p *pool) drop(keep func(relay.EndpointID) bool) {
	p.mu.Lock()
	var gone []*idle
	for k, list := range p.idle {
		if !keep(k) {
			gone = append(gone, list...)
			p.total -= len(list)
			delete(p.idle, k)
			delete(p.seen, k)
		}
	}
	p.mu.Unlock()
	for _, it := range gone {
		_ = it.c.Close()
	}
}

func (p *pool) close() {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	p.drop(func(relay.EndpointID) bool { return false })
}
