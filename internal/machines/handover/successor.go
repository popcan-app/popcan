package handover

import (
	"context"
	"errors"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/role"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

// Successor is the other end of a Mover, on the machine that takes the place and on the one that left it.
type Successor struct {
	// Data is the data folder, Dir the machine's own one and Wishes what it asks of root.
	Data, Dir, Wishes string
	// Digest is the image that runs here.
	Digest func(ctx context.Context) (string, error)
	// Restart ends a server that is not the main one, so that it begins anew in the role on the disk.
	Restart func()
}

var _ helper.Successor = (*Successor)(nil)

func (s *Successor) Ground(context.Context, wire.MainGrounds) error { return errors.ErrUnsupported }

func (s *Successor) Fetch(context.Context, helper.Dial, wire.MainFetches, func(devices.Fetched)) (wire.MainCopied, error) {
	return wire.MainCopied{}, errors.ErrUnsupported
}

func (s *Successor) Drop(context.Context, wire.MainDrops) error { return errors.ErrUnsupported }

func (s *Successor) Begin(context.Context, wire.MainBegins) error { return errors.ErrUnsupported }

func (s *Successor) Clear(context.Context) error { return errors.ErrUnsupported }

func (s *Successor) Side() *wire.MainSide {
	r, err := role.Read(s.Dir)
	if err != nil || r.State == role.Main {
		return nil
	}
	return &wire.MainSide{State: string(r.State), Job: r.Job, Code: r.Code, Keeps: r.State == role.Helps}
}
