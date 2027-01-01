package app

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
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

func (f *fakeCloser) Use(context.Context, string, disks.DiskUseInput) (disks.DiskOrder, error) {
	return disks.DiskOrder{Number: 7}, f.err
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

func TestADiskOfAnotherPopcanIsOpenedForItsBackups(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		f    fakeCloser
		want error
	}{
		"it works":       {fakeCloser{ends: "ok"}, nil},
		"just unplugged": {fakeCloser{ends: "away"}, engine.ErrPlaceGone},
		"never there":    {fakeCloser{err: disks.ErrNotFound}, engine.ErrPlaceGone},
		"two of it":      {fakeCloser{err: disks.ErrDouble}, disks.ErrDouble},
		"broken":         {fakeCloser{ends: "broken"}, engine.ErrFailed},
	} {
		if err := openedDisk(t.Context(), &x.f, "d", time.Microsecond); !errors.Is(err, x.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestOnlyConnectedDisksOfAPopcanAreOffered(t *testing.T) {
	t.Parallel()
	drive := func(print, contents, disk string) disks.DiskDrive {
		return disks.DiskDrive{Print: print, Contents: contents, Maker: "Seagate", Model: "One", Serial: "S" + disk, Size: 5, Parts: []disks.DiskDrivePart{{}, {Disk: disk}}}
	}
	got := onesOfPopcan(disks.DiskList{Servers: []disks.DiskServer{
		{Main: true, New: []disks.DiskDrive{drive("a", "popcan", "new"), drive("b", "popcan", "new"), drive("c", "files", ""), drive("d", "popcan", "")}, Disks: []disks.Disk{
			{Main: true, Drives: []disks.DiskDrive{drive("e", "popcan", "main")}},
			{Drives: []disks.DiskDrive{drive("f", "popcan", "known")}},
			{Drives: []disks.DiskDrive{drive("", "popcan", "away")}},
		}},
		{New: []disks.DiskDrive{drive("g", "popcan", "far")}},
	}})
	ids := []string{}
	for _, d := range got {
		ids = append(ids, d.ID)
	}
	if !slices.Equal(ids, []string{"new", "known"}) || got[0].Model != "Seagate One" || got[0].Serial != "Snew" || got[0].Size != 5 {
		t.Errorf("%+v", got)
	}
}
