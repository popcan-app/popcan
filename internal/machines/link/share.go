package link

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/time/rate"

	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	piece     = 16 << 10
	memory    = 60
	watching  = 10 * time.Second
	copyShare = 4
	copyLeast = 250_000
	// The server asks the phone small things all the time. Only more than this in a second is a picture.
	pictureLeast = 32 << 10
)

// share keeps large copies behind the phone's picture. While one moves, copies get a quarter of the most the line gave in
// a second of the last minute without it, and at least 2 Mbit/s.
type share struct {
	now     func() time.Time
	live    atomic.Int64
	moved   atomic.Int64
	limiter *rate.Limiter

	mu    sync.Mutex
	last  [memory]float64
	next  int
	since time.Time
	held  bool
}

func newShare(now func() time.Time) *share {
	return &share{now: now, limiter: rate.NewLimiter(rate.Inf, piece)}
}

func copies(port uint16) bool {
	return port == wire.PortCopies || port == wire.PortBackups || port == wire.PortMain || port == wire.PortShelf
}

func (s *share) sawPicture(n int) {
	if s.moved.Add(int64(n)) < pictureLeast {
		return
	}
	s.live.Store(s.now().UnixNano())
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.held {
		s.held = true
		most := 0.0
		for _, v := range s.last {
			most = max(most, v)
		}
		s.limiter.SetLimit(rate.Limit(max(most/copyShare, copyLeast)))
	}
}

// measured gets the bytes a second of the whole line, once a second.
func (s *share) measured(speed float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now := s.now(); now.Sub(s.since) >= time.Second {
		s.since = now
		s.moved.Store(0)
	}
	if s.held && s.now().UnixNano()-s.live.Load() > int64(watching) {
		s.held = false
		s.limiter.SetLimit(rate.Inf)
	}
	if !s.held {
		s.last[s.next] = speed
		s.next = (s.next + 1) % memory
	}
}

func (s *share) wait(ctx context.Context, n int) error { return s.limiter.WaitN(ctx, n) }

// shared is a connection of the main machine that takes its share.
type shared struct {
	duplex
	share  *share
	copy   bool
	live   bool
	ctx    context.Context
	cancel context.CancelFunc
	once   sync.Once
	gone   func()
}

func (c *shared) Read(b []byte) (int, error) {
	if c.copy && len(b) > piece {
		b = b[:piece]
	}
	n, err := c.duplex.Read(b)
	if n > 0 {
		c.moved(n)
	}
	return n, err
}

func (c *shared) moved(n int) {
	if c.live {
		c.share.sawPicture(n)
	}
	if c.copy {
		_ = c.share.wait(c.ctx, n)
	}
}

func (c *shared) Write(b []byte) (int, error) {
	if !c.copy {
		c.moved(len(b))
		return c.duplex.Write(b)
	}
	done := 0
	for done < len(b) {
		part := b[done:min(done+piece, len(b))]
		c.moved(len(part))
		n, err := c.duplex.Write(part)
		done += n
		if err != nil {
			return done, err
		}
	}
	return done, nil
}

func (c *shared) Close() error {
	c.once.Do(func() {
		c.cancel()
		c.gone()
	})
	return c.duplex.Close()
}
