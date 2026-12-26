package backup

import (
	"context"

	"github.com/popcan-app/popcan/internal/backup/places"
)

// elsewhere is a Phone that may be on another machine, whose disk then has to hold what is put back.
type elsewhere interface {
	RoomThere(ctx context.Context, more int64) (elsewhere bool, err error)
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

func (p *Popcan) there(ctx context.Context) bool {
	x, ok := p.phone().(elsewhere)
	if !ok {
		return false
	}
	away, _ := x.RoomThere(ctx, 0)
	return away
}
