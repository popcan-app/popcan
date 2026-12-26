// Package carrytest has a copy between machines without a machine.
package carrytest

import (
	"context"
	"maps"
	"sync"

	"github.com/popcan-app/popcan/internal/serverapps/carry"
)

// Opener answers what it is told and writes down what it was asked. Fail has the error of a call by its name: open, sizes,
// warm, last, compare or end.
type Opener struct {
	From, To carry.Size
	Report   carry.Report
	Bytes    int64
	// During runs inside a call, before its answer.
	During func(call string)

	mu    sync.Mutex
	fail  map[string]error
	calls []string
	jobs  map[string]carry.Job
	since []int64
	overs []bool
}

var _ carry.Opener = (*Opener)(nil)

// Fail makes a call fail until it is told nil.
func (o *Opener) Fail(call string, err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fail == nil {
		o.fail = map[string]error{}
	}
	o.fail[call] = err
}

func (o *Opener) said(ctx context.Context, call string) error {
	if o.During != nil {
		o.During(call)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.calls = append(o.calls, call)
	if err := ctx.Err(); err != nil {
		return err
	}
	return o.fail[call]
}

// Calls are all calls in their order, Since what every Last was told, Open the jobs that nobody ended.
func (o *Opener) Calls() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]string{}, o.calls...)
}

func (o *Opener) Since() []int64 {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]int64{}, o.since...)
}

// Overs are which Warm compared a folder that was there before.
func (o *Opener) Overs() []bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]bool{}, o.overs...)
}

func (o *Opener) Jobs() map[string]carry.Job {
	o.mu.Lock()
	defer o.mu.Unlock()
	return maps.Clone(o.jobs)
}

func (o *Opener) Open(ctx context.Context, j carry.Job) (carry.Carrying, error) {
	if err := o.said(ctx, "open"); err != nil {
		return nil, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.jobs == nil {
		o.jobs = map[string]carry.Job{}
	}
	o.jobs[j.ID] = j
	return carrying{o, j.Over}, nil
}

func (o *Opener) End(ctx context.Context, j carry.Job) error {
	if err := o.said(ctx, "end"); err != nil {
		return err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.jobs, j.ID)
	return nil
}

type carrying struct {
	o    *Opener
	over bool
}

func (c carrying) Sizes(ctx context.Context) (from, to carry.Size, err error) {
	return c.o.From, c.o.To, c.o.said(ctx, "sizes")
}

func (c carrying) Warm(ctx context.Context) error {
	c.o.mu.Lock()
	c.o.overs = append(c.o.overs, c.over)
	c.o.mu.Unlock()
	return c.o.said(ctx, "warm")
}

func (c carrying) Last(ctx context.Context, since int64) (carry.Report, error) {
	c.o.mu.Lock()
	c.o.since = append(c.o.since, since)
	c.o.mu.Unlock()
	return c.o.Report, c.o.said(ctx, "last")
}

func (c carrying) Compare(ctx context.Context) (carry.Report, error) {
	r := c.o.Report
	r.Deep = true
	return r, c.o.said(ctx, "compare")
}

func (c carrying) Moved() int64 { return c.o.Bytes }
func (carrying) Close() error   { return nil }
