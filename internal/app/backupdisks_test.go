package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/disks"
)

type fakeCloser struct {
	things []disks.DiskThing
	err    error
	ends   string
	closed int
	asked  int
}

func (f *fakeCloser) UsedBy(context.Context, string) ([]disks.DiskThing, error) {
	return f.things, f.err
}

func (f *fakeCloser) Close(context.Context, string, bool) (disks.DiskOrder, error) {
	f.closed++
	return disks.DiskOrder{Number: 7}, nil
}

func (f *fakeCloser) Orders(context.Context, string) ([]disks.DiskOrder, error) {
	out := []disks.DiskOrder{{Number: 8, Code: "ok"}, {Number: 7}}
	if f.asked++; f.asked > 1 {
		out[1].Code = f.ends
	}
	return out, nil
}

func TestADiskIsTakenOutOnlyWhenNothingButBackupsLiesThere(t *testing.T) {
	t.Parallel()
	backups, app := disks.DiskThing{Kind: "backups"}, disks.DiskThing{Kind: "app"}
	for name, x := range map[string]struct {
		f      fakeCloser
		out    bool
		closed int
		fails  bool
	}{
		"only backups":       {fakeCloser{things: []disks.DiskThing{backups}, ends: "ok"}, true, 1, false},
		"an app too":         {fakeCloser{things: []disks.DiskThing{backups, app}, ends: "ok"}, false, 0, false},
		"nobody knows":       {fakeCloser{things: []disks.DiskThing{backups}, err: disks.ErrUnclear}, false, 0, true},
		"something holds it": {fakeCloser{things: []disks.DiskThing{backups}, ends: "busy"}, false, 1, true},
		"nobody took it up":  {fakeCloser{ends: disks.CodeLost}, false, 1, true},
	} {
		out, err := unplugged(t.Context(), &x.f, "d", time.Microsecond)
		if out != x.out || (err != nil) != x.fails || x.f.closed != x.closed {
			t.Errorf("%s: %t %v, closed %d times", name, out, err, x.f.closed)
		}
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if out, err := unplugged(ctx, &fakeCloser{}, "d", time.Hour); out || !errors.Is(err, context.Canceled) {
		t.Error(out, err)
	}
}
