package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/objects"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
)

type oneRuntime struct{ run.Runtime }

func (o oneRuntime) Apps(context.Context, string) (run.Runtime, error) { return o.Runtime, nil }

// seatless is an engine that knows no further disk.
type seatless struct{ run.Runtime }

func TestTheRoomOfAStorageIsThatOfItsDisk(t *testing.T) {
	t.Parallel()
	const big = "0b1e7a52-3c4d-4e5f-8a9b-0c1d2e3f4a5b"
	f := runtest.NewFake(time.Now)
	f.Disk(big, 70, 100)
	g := serverAppGround{runtimes: oneRuntime{f}, disk: func(context.Context, string) (int64, int64) { return 7, 10 }}
	is := func(disk string, free, total int64, want error) {
		t.Helper()
		a, b, err := g.roomOn(t.Context(), "", disk)
		if a != free || b != total || !errors.Is(err, want) {
			t.Fatal(a, b, err)
		}
	}
	is("", 7, 10, nil)
	is(big, 70, 100, nil)
	f.Unplug(big)
	is(big, 0, 0, objects.ErrDiskAway)
	g.runtimes = oneRuntime{seatless{f}}
	is(big, 0, 0, objects.ErrUnsupported)
	is("", 7, 10, nil)
}
