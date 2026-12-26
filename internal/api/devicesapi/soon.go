package devicesapi

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/sidecar"
)

// soonWait is how long the panel waits for a phone on another machine before it gets what was read last.
const soonWait = 5 * time.Second

// lately is what the panel read last from a phone on another machine.
type lately struct {
	mu   sync.Mutex
	n    int
	last map[string]answer
}

type answer struct {
	n  int
	v  any
	at time.Time
}

// known is a read with the time it is from when the phone did not answer now.
type known[T any] struct {
	ReadAt string `header:"X-Popcan-Read-At" doc:"In Unix seconds, when the phone's machine does not answer now and this was read before; absent for a fresh answer"`
	Body   T
}

func (l *lately) begin() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.n++
	return l.n
}

func (l *lately) keep(key string, n int, v any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.last == nil {
		l.last = map[string]answer{}
	}
	if l.last[key].n < n {
		l.last[key] = answer{n, v, time.Now()}
	}
}

func (l *lately) forget() {
	l.mu.Lock()
	defer l.mu.Unlock()
	clear(l.last)
}

func (l *lately) known(key string) (answer, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.last[key]
	return a, ok
}

func cut(err error) bool {
	for _, e := range []error{fleet.ErrAway, devices.ErrUnavailable, sidecar.ErrUnavailable, deviceapi.ErrClosed, context.DeadlineExceeded} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// soon runs a read. The owner's panel does not sit out a broken line to a phone on another machine: it gets what was
// read last, or the reason. The read goes on meanwhile, for the next one who asks.
func soon[T any](ctx context.Context, h *Handler, key string, f func(context.Context) (T, error)) (*known[T], error) {
	if p, _ := api.PrincipalFrom(ctx); p.Kind != "owner" || !h.m.Elsewhere(ctx) {
		ctx, stop := context.WithTimeout(ctx, callWait)
		defer stop()
		v, err := f(ctx)
		if err != nil {
			return nil, Err(err)
		}
		return &known[T]{Body: v}, nil
	}
	type result struct {
		v   T
		err error
	}
	n, done := h.lately.begin(), make(chan result, 1)
	go func() {
		ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), callWait)
		defer stop()
		v, err := f(ctx)
		switch {
		case err == nil:
			h.lately.keep(key, n, v)
		case errors.Is(err, fleet.ErrOff), errors.Is(err, fleet.ErrNotRunning) && !cut(err):
			h.lately.forget()
		}
		done <- result{v, err}
	}()
	late := time.NewTimer(h.soon)
	defer late.Stop()
	var r result
	select {
	case r = <-done:
		if r.err == nil {
			return &known[T]{Body: r.v}, nil
		}
		if !cut(r.err) {
			return nil, Err(r.err)
		}
	case <-late.C:
		r.err = huma.Error504GatewayTimeout("the phone's machine does not answer at the moment; try again in a minute")
	case <-ctx.Done():
		return nil, Err(ctx.Err())
	}
	if a, ok := h.lately.known(key); ok {
		return &known[T]{ReadAt: strconv.FormatInt(a.at.Unix(), 10), Body: a.v.(T)}, nil
	}
	return nil, Err(r.err)
}

// read is soon for one question to the phone.
func read[T any](ctx context.Context, h *Handler, key string, f func(context.Context, *deviceapi.Client) (T, error)) (*known[T], error) {
	return soon(ctx, h, key, func(ctx context.Context) (out T, err error) {
		err = h.over(ctx, h.m.Do, func(ctx context.Context, c *deviceapi.Client) error {
			out, err = f(ctx, c)
			return err
		})
		return out, err
	})
}
