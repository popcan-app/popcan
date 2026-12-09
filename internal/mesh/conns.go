package mesh

import (
	"net"
	"sync"

	"github.com/popcan-app/contracts/relay"
)

type conns struct {
	mu     sync.Mutex
	max    int
	open   map[*conn]struct{}
	closed bool
}

type conn struct {
	net.Conn
	key  relay.EndpointID
	set  *conns
	once sync.Once
	err  error
}

func (s *conns) add(c net.Conn, key relay.EndpointID) (*conn, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || len(s.open) >= s.max {
		return nil, false
	}
	out := &conn{Conn: c, key: key, set: s}
	if s.open == nil {
		s.open = map[*conn]struct{}{}
	}
	s.open[out] = struct{}{}
	return out, true
}

func (c *conn) Close() error {
	c.once.Do(func() {
		c.set.mu.Lock()
		delete(c.set.open, c)
		c.set.mu.Unlock()
		c.err = c.Conn.Close()
	})
	return c.err
}

func (s *conns) drop(keep func(relay.EndpointID) bool) {
	s.mu.Lock()
	var gone []*conn
	for c := range s.open {
		if !keep(c.key) {
			gone = append(gone, c)
		}
	}
	s.mu.Unlock()
	for _, c := range gone {
		_ = c.Close()
	}
}

func (s *conns) close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.drop(func(relay.EndpointID) bool { return false })
}

func (s *conns) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.open)
}
