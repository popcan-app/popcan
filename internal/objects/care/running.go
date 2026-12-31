package care

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/objects/desk"
)

// copying is the copy of a bucket the clock makes, which nobody waits for and which can be ended.
type copying struct {
	mu     sync.Mutex
	bucket string
	cut    context.CancelFunc
	over   chan struct{}
	// gone are buckets that are being deleted, since when. still is how many apps stand still and go first.
	gone  map[string]time.Time
	still int
}

// begin answers false while no copy of the bucket may begin. end says whether the copy was cut.
func (c *copying) begin(ctx context.Context, bucket string) (_ context.Context, end func() bool, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, gone := c.gone[bucket]; gone || c.still > 0 {
		return nil, nil, false
	}
	ctx, cut := context.WithCancel(ctx)
	c.bucket, c.cut, c.over = bucket, cut, make(chan struct{})
	return ctx, func() bool {
		was := ctx.Err() != nil
		cut()
		c.mu.Lock()
		defer c.mu.Unlock()
		close(c.over)
		c.bucket, c.cut, c.over = "", nil, nil
		return was
	}, true
}

// end cuts the copy of a bucket that is deleted. It answers what tells when that is over, nil without one.
func (c *copying) end(bucket string, now time.Time) <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gone[bucket] = now
	if c.cut == nil || c.bucket != bucket {
		return nil
	}
	c.cut()
	return c.over
}

// first cuts the copy that runs and lets none begin until the answer is called.
func (c *copying) first() func() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.still++
	if c.cut != nil {
		c.cut()
	}
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.still--
	}
}

func (c *copying) forget(all []desk.Kept, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	maps.DeleteFunc(c.gone, func(bucket string, at time.Time) bool {
		return now.Sub(at).Abs() >= goneFor || !slices.ContainsFunc(all, func(k desk.Kept) bool { return k.Name == bucket })
	})
}
