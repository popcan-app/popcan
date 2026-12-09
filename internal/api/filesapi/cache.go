package filesapi

import (
	"container/list"
	"errors"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
)

type listingKey struct {
	device        string
	path          string
	offset, limit int
}

type cached struct {
	key listingKey
	l   Listing
}

type listingCache struct {
	mu    sync.Mutex
	max   int
	now   func() time.Time
	order *list.List
	items map[listingKey]*list.Element
}

func newListingCache(maxItems int, now func() time.Time) *listingCache {
	return &listingCache{max: maxItems, now: now, order: list.New(), items: map[listingKey]*list.Element{}}
}

func asleep(err error) bool {
	return errors.Is(err, fleet.ErrNotRunning) || errors.Is(err, devices.ErrUnavailable)
}

func (c *listingCache) put(k listingKey, l Listing) {
	l.Cached, l.CachedAt = true, c.now().UnixMilli()
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.items[k]; ok {
		e.Value = cached{k, l}
		c.order.MoveToFront(e)
		return
	}
	c.items[k] = c.order.PushFront(cached{k, l})
	for c.order.Len() > c.max {
		last := c.order.Back()
		c.order.Remove(last)
		delete(c.items, last.Value.(cached).key)
	}
}

func (c *listingCache) get(k listingKey, cause error) (Listing, bool) {
	if errors.Is(cause, devices.ErrNotFound) {
		c.forget(k.device)
	}
	if !asleep(cause) {
		return Listing{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.items[k]
	if !ok {
		return Listing{}, false
	}
	c.order.MoveToFront(e)
	return e.Value.(cached).l, true
}

func (c *listingCache) forget(device string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, e := range c.items {
		if k.device == device {
			c.order.Remove(e)
			delete(c.items, k)
		}
	}
}
