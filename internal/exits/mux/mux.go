package mux

import (
	"cmp"
	"context"
	"errors"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/exits"
)

type Validator interface {
	Validate(specs []exits.Spec) error
}

type Pool struct {
	kinds map[string]exits.Pool
	order []string

	mu     sync.Mutex
	owner  map[string]exits.Pool
	closed bool
}

func New(kinds map[string]exits.Pool) *Pool {
	p := &Pool{kinds: kinds, owner: map[string]exits.Pool{}}
	for k := range kinds {
		p.order = append(p.order, k)
	}
	slices.Sort(p.order)
	return p
}

func (p *Pool) Validate(specs []exits.Spec) error {
	_, err := p.group(specs)
	return err
}

func (p *Pool) group(specs []exits.Spec) (map[string][]exits.Spec, error) {
	if err := exits.Check(specs); err != nil {
		return nil, err
	}
	groups := map[string][]exits.Spec{}
	for _, s := range specs {
		if _, ok := p.kinds[s.Kind]; !ok {
			return nil, exits.ErrSpec
		}
		groups[s.Kind] = append(groups[s.Kind], s)
	}
	for _, k := range p.order {
		if v, ok := p.kinds[k].(Validator); ok {
			if err := v.Validate(groups[k]); err != nil {
				return nil, err
			}
		}
	}
	return groups, nil
}

func (p *Pool) Apply(ctx context.Context, specs []exits.Spec) error {
	groups, err := p.group(specs)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return exits.ErrClosed
	}
	var errs []error
	owner := map[string]exits.Pool{}
	for _, k := range p.order {
		sub := p.kinds[k]
		if err := sub.Apply(ctx, groups[k]); err != nil {
			errs = append(errs, err)
			for id, o := range p.owner {
				if o == sub {
					owner[id] = o
				}
			}
			continue
		}
		for _, s := range groups[k] {
			owner[s.ID] = sub
		}
	}
	p.owner = owner
	return errors.Join(errs...)
}

func (p *Pool) pool(exit string) (exits.Pool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, exits.ErrClosed
	}
	o, ok := p.owner[exit]
	if !ok {
		return nil, exits.ErrUnknown
	}
	return o, nil
}

func (p *Pool) Dial(ctx context.Context, exit, network, addr string) (net.Conn, error) {
	o, err := p.pool(exit)
	if err != nil {
		return nil, err
	}
	return o.Dial(ctx, exit, network, addr)
}

func (p *Pool) Probe(ctx context.Context, exit string) (time.Duration, error) {
	o, err := p.pool(exit)
	if err != nil {
		return 0, err
	}
	return o.Probe(ctx, exit)
}

func (p *Pool) Health() []exits.Health {
	out := []exits.Health{}
	for _, k := range p.order {
		out = append(out, p.kinds[k].Health()...)
	}
	slices.SortFunc(out, func(a, b exits.Health) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

func (p *Pool) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	p.owner = map[string]exits.Pool{}
	p.mu.Unlock()
	var errs []error
	for _, k := range p.order {
		errs = append(errs, p.kinds[k].Close())
	}
	return errors.Join(errs...)
}
