package remote

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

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

// Leave ends the bond and removes what lies there. A machine that left already is no error.
func (p *Provider) Leave(ctx context.Context) error {
	err := p.tell(ctx, wire.MachineLeave, wire.Leave{Data: true})
	if errors.Is(err, wire.ErrClosed) {
		return nil
	}
	return err
}

// Speed is what one connection from the machine carries, in bits a second.
func (p *Provider) Speed(ctx context.Context) (int64, error) {
	if p.quiet() {
		return 0, wire.ErrAway
	}
	began := time.Now()
	ctx, cancel := context.WithTimeout(ctx, speedWait)
	defer cancel()
	res, err := p.request(ctx, http.MethodGet, wire.SpeedPath, nil)
	if err != nil {
		p.unheard(began)
		return 0, wire.ErrAway
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return 0, wire.ErrProtocol
	}
	first, n, b := time.Now(), int64(0), make([]byte, 64<<10)
	for time.Since(first) < speedLasts {
		k, err := res.Body.Read(b)
		n += int64(k)
		if err != nil {
			if !errors.Is(err, io.EOF) {
				return 0, wire.ErrAway
			}
			break
		}
	}
	return int64(float64(n*8) / max(time.Since(first).Seconds(), 0.001)), nil
}
