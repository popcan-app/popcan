package remote

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const (
	speedLasts = 3 * time.Second
	speedWait  = 10 * time.Second
)

func (p *Provider) tell(ctx context.Context, kind wire.Kind, args any) error {
	_, err := give(ctx, p, kind, 0, args, nil, nothing)
	return err
}

// Look tells the machine where to look for this one.
func (p *Provider) Look(ctx context.Context, a wire.Addresses) error {
	return p.tell(ctx, wire.MachineAddresses, a)
}

// Want replaces what the machine asks of its own root.
func (p *Provider) Want(ctx context.Context, w wire.Wants) error {
	return p.tell(ctx, wire.MachineWants, w)
}

// Upgrade asks for another image of Popcan. That it runs shows only in the facts later.
func (p *Provider) Upgrade(ctx context.Context, digest string) error {
	return p.tell(ctx, wire.MachineUpdate, wire.Update{Digest: digest})
}

// System asks root there to look for updates, to install them or to restart the machine. How it ended shows in the facts.
func (p *Provider) System(ctx context.Context, w wire.SystemWish) error {
	return p.tell(ctx, wire.MachineSystem, w)
}

// Disks gives root of the machine an order about its disks.
func (p *Provider) Disks(ctx context.Context, w wire.DiskWish) error {
	return p.tell(ctx, wire.MachineDisks, w)
}

// Leave ends the bond and removes what lies there. A machine that left already is no error.
func (p *Provider) Leave(ctx context.Context) error {
	err := p.tell(ctx, wire.MachineLeave, wire.Leave{Data: true})
	if errors.Is(err, wire.ErrClosed) {
		return nil
	}
	return err
}

// Speed is what the machine sends, in bits a second, over as many connections as a copy uses.
func (p *Provider) Speed(ctx context.Context) (int64, error) {
	if p.quiet() {
		return 0, wire.ErrAway
	}
	began := time.Now()
	ctx, cancel := context.WithTimeout(ctx, speedWait)
	defer cancel()
	answers, errs := make([]*http.Response, link.CopyStreams), make([]error, link.CopyStreams)
	var wg sync.WaitGroup
	for i := range answers {
		wg.Go(func() { answers[i], errs[i] = p.request(ctx, http.MethodGet, wire.SpeedPath, nil) }) //nolint:bodyclose // closed below
	}
	wg.Wait()
	defer func() {
		for _, res := range answers {
			if res != nil {
				_ = res.Body.Close()
			}
		}
	}()
	if errors.Join(errs...) != nil {
		p.unheard(began)
		return 0, wire.ErrAway
	}
	for _, res := range answers {
		if res.StatusCode != http.StatusOK {
			return 0, wire.ErrProtocol
		}
	}
	first, n := time.Now(), atomic.Int64{}
	counts, stop := context.WithTimeout(ctx, speedLasts)
	defer stop()
	for i, res := range answers {
		wg.Go(func() {
			b := make([]byte, 64<<10)
			for counts.Err() == nil {
				k, err := res.Body.Read(b)
				n.Add(int64(k))
				if err != nil {
					// With one connection less the rest would not say what all of them carry.
					stop()
					if !errors.Is(err, io.EOF) {
						errs[i] = err
					}
					return
				}
			}
		})
	}
	wg.Wait()
	if errors.Join(errs...) != nil {
		return 0, wire.ErrAway
	}
	return int64(float64(n.Load()*8) / max(time.Since(first).Seconds(), 0.001)), nil
}
