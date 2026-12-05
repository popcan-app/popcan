package notify

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	maxDigest = 100
	digestAt  = 9
)

type Values interface {
	Get(ctx context.Context, key string) string
	Location(ctx context.Context) *time.Location
}

type Failure struct {
	Sender string
	Title  string
	Body   string
}

type Post func(ctx context.Context, f Failure) error

type Router struct {
	v    Values
	post Post
	now  func() time.Time

	mu      sync.Mutex
	pending []Failure
	dropped int
	lastDay string
}

func New(v Values, post Post, now func() time.Time) *Router {
	return &Router{v: v, post: post, now: now}
}

func (r *Router) AppNotifications(ctx context.Context) bool {
	return r.v.Get(ctx, "notify.apps") != "off"
}

func (r *Router) Failed(ctx context.Context, f Failure) error {
	if r.v.Get(ctx, "notify.failed") != "digest" {
		return r.post(ctx, f)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.pending) < maxDigest {
		r.pending = append(r.pending, f)
	} else {
		r.dropped++
	}
	return nil
}

func (r *Router) Pending() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.pending) + r.dropped
}

func (r *Router) Tick(ctx context.Context) error {
	now := r.now().In(r.v.Location(ctx))
	day := now.Format(time.DateOnly)
	r.mu.Lock()
	due := now.Hour() >= digestAt && r.lastDay != day
	if !due || (len(r.pending) == 0 && r.dropped == 0) {
		if due {
			r.lastDay = day
		}
		r.mu.Unlock()
		return nil
	}
	items, dropped := r.pending, r.dropped
	r.pending, r.dropped, r.lastDay = nil, 0, day
	r.mu.Unlock()
	var b strings.Builder
	for _, it := range items {
		fmt.Fprintf(&b, "• %s: %s\n", it.Sender, it.Title)
	}
	if dropped > 0 {
		fmt.Fprintf(&b, "• and %d more\n", dropped)
	}
	n := len(items) + dropped
	title := "1 failure since the last digest"
	if n != 1 {
		title = fmt.Sprintf("%d failures since the last digest", n)
	}
	return r.post(ctx, Failure{Sender: "Daily digest", Title: title, Body: strings.TrimSpace(b.String())})
}
