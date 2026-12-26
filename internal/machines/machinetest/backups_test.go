package machinetest_test

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/backup/enginetest"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/copies"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/remote"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

func TestTheBackupsOfAPhoneOnAnotherMachine(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
	defer cancel()
	p := &popcan{t: t, net: machinetest.NewNet(1), key: machinetest.NewKey(t), allow: func(_ string, port uint16) bool { return port == wire.PortBackups }}
	p.desk = machinetest.NewDesk(p.key.Public(), machinetest.NewClock(), mainAt.String())
	door := copies.NewDoor(func(string) (int64, error) { return 1 << 40, nil }, slog.New(slog.DiscardHandler))
	serve := func() {
		p.serve()
		l, err := p.Listen(netip.AddrPortFrom(wire.Main, wire.PortBackups))
		if err != nil {
			t.Fatal(err)
		}
		go func() { _ = door.Serve(l) }()
	}
	serve()
	t.Cleanup(func() { p.stop() })
	panel := httptest.NewServer(http.HandlerFunc(p.hello))
	t.Cleanup(panel.Close)

	disk := machinetest.NewDisk(t)
	begun, on := make(chan struct{}), make(chan struct{})
	held := false
	disk.Run = func(engine.Command) {
		if held {
			begun <- struct{}{}
			<-on
		}
	}
	open := helper.Through(link.HelperOptions{Bind: p.net.Bind(helperAt)})
	facts := func(context.Context) wire.Facts { return wire.Facts{Protocol: wire.Protocol} }
	dir, wishes := filepath.Join(t.TempDir(), "machine"), filepath.Join(t.TempDir(), "host")
	joined, err := helper.Join(ctx, helper.Joining{Dir: dir, Wishes: wishes, Open: open, Facts: facts, HTTP: panel.Client(), Phone: disk}, panel.URL, p.desk.NewCode(t).Open())
	if err != nil {
		t.Fatal(err)
	}
	run := func() (end func()) {
		ctx, stop := context.WithCancel(ctx)
		ended := make(chan error, 1)
		go func() {
			ended <- helper.Run(ctx, helper.Options{Dir: dir, Wishes: wishes, Phone: disk, Open: open, Facts: facts, Backups: func(dial helper.Dial) engine.Engine { return disk.Backups(dial) }})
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
	far := remote.New(remote.Options{
		Net: p, Address: joined.Address, Term: func() wire.Term { return joined.Term }, Placement: func() int64 { return 1 },
		Settings: func(context.Context, string) wire.PhoneSettings { return wire.PhoneSettings{} },
	})
	t.Cleanup(func() { _ = far.Close() })

	if _, err := far.Create(ctx, devices.Spec{ID: "phone", Name: "Phone", Kind: devices.Phone, SidecarToken: strings.Repeat("k", 40)}); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(disk.Data("phone"), "file")
	fill := func() {
		b := make([]byte, 1<<20)
		if _, err := io.ReadFull(rand.Reader, b); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	eng := &copies.Engine{
		Engine: restic.New(enginetest.Local{Program: enginetest.Program(t, restic.Version), Cache: t.TempDir()}), Door: door, Scratch: filepath.Join(t.TempDir(), "bring"), Now: time.Now,
		Phone: func(context.Context) (copies.Machine, error) { return far, nil },
	}
	area := engine.Area{Name: "phone", Key: engine.NewSecret("key of all"), Reach: engine.Reach{Folder: filepath.Join(t.TempDir(), "phone")}}
	if err := eng.Init(ctx, area, nil); err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		s   engine.Snapshot
		err error
	}
	save := func(ctx context.Context) <-chan outcome {
		t.Helper()
		fill()
		c, err := far.CreateSnapshot(ctx, "phone", "Backup", nil)
		if err != nil {
			t.Fatal(err)
		}
		out := make(chan outcome, 1)
		go func() {
			s, err := eng.Backup(ctx, area, engine.Source{Volume: far.SnapshotVolume("phone", c.ID)}, []string{"popcan.format:3"}, nil)
			out <- outcome{s, err}
		}()
		return out
	}
	there := func(want int) {
		t.Helper()
		l, err := eng.List(ctx, area)
		if err != nil || len(l) != want {
			t.Fatalf("%d backups, want %d: %v", len(l), want, err)
		}
		if _, err := eng.Check(ctx, area, 1, 1); err != nil {
			t.Fatalf("the area is not whole: %v", err)
		}
	}

	held = true
	got := save(ctx)
	<-begun
	p.net.Cut(helperAt, true)
	on <- struct{}{}
	time.Sleep(4 * time.Second)
	p.net.Cut(helperAt, false)
	if r := <-got; r.err != nil || r.s.Files != 1 {
		t.Fatalf("after a cut: %+v", r)
	}
	there(1)

	got = save(ctx)
	<-begun
	p.stop()
	on <- struct{}{}
	serve()
	if r := <-got; r.err != nil {
		t.Fatalf("after the line was made anew: %+v", r)
	}
	there(2)

	got = save(ctx)
	<-begun
	go func() { on <- struct{}{} }()
	end()
	end = run()
	if r := <-got; !errors.Is(r.err, engine.ErrInterrupted) || !errors.Is(r.err, engine.ErrElsewhere) {
		t.Fatalf("after a restart of the helper: %+v", r)
	}
	there(2)

	forgets, leave := context.WithCancel(ctx)
	got = save(forgets)
	<-begun
	leave()
	if r := <-got; !errors.Is(r.err, engine.ErrInterrupted) {
		t.Fatalf("the main machine left: %+v", r)
	}
	there(2)
	next := save(ctx)
	on <- struct{}{}
	<-begun
	on <- struct{}{}
	r := <-next
	if r.err != nil {
		t.Fatalf("beside a run nobody waits for: %+v", r)
	}
	there(3)

	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	fill()
	bring := func() (string, <-chan error) {
		t.Helper()
		c, err := far.EmptySnapshot(ctx, "phone", "From a backup", nil)
		if err != nil {
			t.Fatal(err)
		}
		out := make(chan error, 1)
		go func() {
			out <- eng.Restore(ctx, area, r.s.ID, "", engine.Target{Volume: far.SnapshotVolume("phone", c.ID)}, nil)
		}()
		return c.ID, out
	}
	_, brought := bring()
	<-begun
	go func() { on <- struct{}{} }()
	end()
	end = run()
	if err := <-brought; !errors.Is(err, engine.ErrInterrupted) || !errors.Is(err, engine.ErrElsewhere) {
		t.Fatalf("after a restart of the helper: %v", err)
	}
	copied, brought := bring()
	<-begun
	p.net.Cut(helperAt, true)
	on <- struct{}{}
	time.Sleep(4 * time.Second)
	p.net.Cut(helperAt, false)
	if err := <-brought; err != nil {
		t.Fatalf("after a cut: %v", err)
	}
	if err := far.RestoreSnapshot(ctx, "phone", copied); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != string(want) {
		t.Fatalf("the phone is not as it was: %d bytes, %v", len(b), err)
	}
	there(3)
}
