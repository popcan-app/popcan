package backup

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/popcan-app/popcan/internal/backup/places"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const reachPause = 500 * time.Millisecond

var errPhoneAway = fmt.Errorf("nothing was begun: %w", fleet.ErrAway)

// elsewhere is a Phone that may be on another machine, whose disk then has to hold what is put back.
type elsewhere interface {
	RoomThere(ctx context.Context, more int64) (elsewhere bool, err error)
	FreeThere(ctx context.Context) (free int64, elsewhere bool, err error)
}

// moreHere is how much of more a restore takes on this server. For a phone on another machine that is only what is
// brought here first from the place of the backup.
func (p *Popcan) moreHere(ctx context.Context, more, size int64, place string) (int64, error) {
	x, ok := p.phone().(elsewhere)
	if !ok {
		return more, nil
	}
	away, err := x.RoomThere(ctx, more)
	switch {
	case err != nil:
		return 0, err
	case !away:
		return more, nil
	case place == places.Here:
		return 0, nil
	}
	return size, nil
}

// reach waits for the machine of a phone elsewhere, which comes back a moment after a restart or a cut.
func (p *Popcan) reach(ctx context.Context) error {
	x, ok := p.phone().(elsewhere)
	if !ok {
		return nil
	}
	short, stop := context.WithTimeout(ctx, p.reachWait)
	defer stop()
	for {
		_, _, err := x.FreeThere(short)
		if !errors.Is(err, wire.ErrAway) && !errors.Is(err, context.DeadlineExceeded) {
			return nil
		}
		select {
		case <-short.Done():
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errPhoneAway
		case <-time.After(reachPause):
		}
	}
}

// fullThere says that a restore which was given up halfway had no room on the disk of the phone's machine.
func (p *Popcan) fullThere(ctx context.Context, err error) bool {
	if !errors.Is(err, fleet.ErrGivenUp) || !errors.Is(err, fleet.ErrHalf) {
		return false
	}
	free := p.s.freeBytes()
	if x, ok := p.phone().(elsewhere); ok {
		there, away, err := x.FreeThere(ctx)
		if err != nil && !errors.Is(err, fleet.ErrUnsupported) {
			return false
		}
		if away {
			free = there
		}
	}
	return free > 0 && free < spare
}

func (p *Popcan) there(ctx context.Context) bool {
	x, ok := p.phone().(elsewhere)
	if !ok {
		return false
	}
	away, _ := x.RoomThere(ctx, 0)
	return away
}
