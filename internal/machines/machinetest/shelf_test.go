package machinetest_test

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/clouds/cloudtest"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/backup/rest"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/shelf"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

// TestBackupsOnTheShelfOfAnotherMachine goes through the tunnel, with a cut and a restart of the other machine, to the
// folder a new server finds them in.
func TestBackupsOnTheShelfOfAnotherMachine(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	p := &popcan{t: t, net: machinetest.NewNet(1), key: machinetest.NewKey(t)}
	p.desk = machinetest.NewDesk(p.key.Public(), machinetest.NewClock(), mainAt.String())
	p.serve()
	t.Cleanup(func() { p.stop() })
	panel := httptest.NewServer(http.HandlerFunc(p.hello))
	t.Cleanup(panel.Close)

	disk := machinetest.NewDisk(t)
	open := helper.Through(link.HelperOptions{Bind: p.net.Bind(helperAt)})
	facts := func(context.Context) wire.Facts { return wire.Facts{Protocol: wire.Protocol} }
	dir, wishes := filepath.Join(t.TempDir(), "machine"), filepath.Join(t.TempDir(), "host")
	joined, err := helper.Join(ctx, helper.Joining{Dir: dir, Wishes: wishes, Open: open, Facts: facts, HTTP: panel.Client(), Phone: disk}, panel.URL, p.desk.NewCode(t).Open())
	if err != nil {
		t.Fatal(err)
	}
	keeps := shelf.New(filepath.Join(t.TempDir(), "shelf"), func(string) (int64, int64, error) { return 1 << 40, 1 << 40, nil }, time.Now, slog.New(slog.DiscardHandler))
	run := func() (end func()) {
		ctx, stop := context.WithCancel(ctx)
		ended := make(chan error, 1)
		go func() {
			ended <- helper.Run(ctx, helper.Options{Dir: dir, Wishes: wishes, Phone: disk, Open: open, Facts: facts, Shelf: keeps})
		}()
		return func() {
			stop()
			if err := <-ended; err != nil {
				t.Errorf("the helper ended: %v", err)
			}
		}
	}
	end := run()
	defer func() { end() }()

	door := rest.New(time.Now)
	defer door.Close()
	drive := shelf.Through(func(ctx context.Context, _ string) (net.Conn, error) {
		return p.Dial(ctx, netip.AddrPortFrom(joined.Address, wire.PortShelf))
	}).Open("m_far")
	files, err := drive.Area(ctx, "popcan-aaaaaaaa/popcan")
	if err != nil {
		t.Fatal(err)
	}
	eng := restic.New(enginetest.Local{Program: enginetest.Program(t, restic.Version), Cache: t.TempDir()})
	area := engine.Area{Name: "popcan", Key: engine.NewSecret("key of all"), Reach: cloudtest.Reach(door.Open(files), cloudtest.Way(t, door))}
	enginetest.Trip(t, eng, area)

	p.net.Cut(helperAt, true)
	back := time.AfterFunc(4*time.Second, func() { p.net.Cut(helperAt, false) })
	defer back.Stop()
	if l, err := eng.List(ctx, area); err != nil || len(l) != 1 {
		t.Fatalf("after a cut: %v %v", l, err)
	}
	end()
	end = run()
	if l, err := eng.List(ctx, area); err != nil || len(l) != 1 {
		t.Fatalf("after a restart of the helper: %v %v", l, err)
	}

	out := filepath.Join(t.TempDir(), "disk")
	if n, err := keeps.Export(ctx, out, false); err != nil || n == 0 {
		t.Fatal(n, err)
	}
	moved := engine.Area{Name: "popcan", Key: area.Key, Reach: engine.Reach{Folder: filepath.Join(out, "popcan-aaaaaaaa", "popcan")}}
	if l, err := eng.List(ctx, moved); err != nil || len(l) != 1 {
		t.Fatalf("in the folder for a new server: %v %v", l, err)
	}
	all := filepath.Join(t.TempDir(), "all")
	if n, err := keeps.Export(ctx, all, true); err != nil || n == 0 {
		t.Fatal(n, err)
	}
	moved.Reach.Folder = filepath.Join(all, "popcan-aaaaaaaa", "popcan")
	if l, err := eng.List(ctx, moved); err != nil || len(l) != 2 {
		t.Fatalf("with what was deleted: %v %v", l, err)
	}
	if _, err := eng.Check(ctx, moved, 1, 1); err != nil {
		t.Fatalf("with what was deleted it is not whole: %v", err)
	}
}
