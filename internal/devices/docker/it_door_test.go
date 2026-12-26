//go:build it

package docker

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"slices"
	"testing"
	"time"

	backup "github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/machines/copies"
	"github.com/popcan-app/popcan/internal/machines/remote"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

// itThere is the machine with the phone: its containers reach the door through dial alone.
type itThere struct{ engine backup.Engine }

func (itThere) Address() netip.Addr { return netip.MustParseAddr("127.0.0.1") }

func (itThere) area(b wire.Backup) backup.Area {
	at := netip.AddrPortFrom(wire.Main, wire.PortBackups)
	return backup.Area{Name: "phone", Key: backup.NewSecret(b.Password), Hint: b.Hint, Reach: backup.Reach{
		URL: "rest:http://" + at.String() + "/" + b.Run + "/", Ends: []backup.End{{Host: wire.Main.String(), Port: wire.PortBackups}},
	}}
}

func (m itThere) Save(ctx context.Context, id, snap string, b wire.Backup, _ func(devices.Fetched)) (wire.Saved, error) {
	s, err := m.engine.Backup(ctx, m.area(b), backup.Source{Volume: id + "-" + snap, At: b.At}, b.Tags, nil)
	return wire.Saved{Snapshot: s.ID, Files: s.Files, Size: s.Size, Unread: s.Unread}, err
}

func (m itThere) Bring(ctx context.Context, id, snap string, b wire.Backup, _ func(devices.Fetched)) error {
	return m.engine.Restore(ctx, m.area(b), b.Snapshot, "", backup.Target{Volume: id + "-" + snap}, nil)
}

func TestITBackupOfThePhoneThroughTheDoor(t *testing.T) {
	there, here := itBackups(t, "it-there"), itBackups(t, "it-here")
	door := copies.NewDoor(func(string) (int64, error) { return 1 << 40, nil }, slog.New(slog.DiscardHandler))
	at := httptest.NewServer(http.HandlerFunc(door.ServeHTTP))
	t.Cleanup(at.Close)
	cut := false
	there.Through(func(ctx context.Context, address string) (net.Conn, error) {
		if address != "10.77.0.1:7420" {
			t.Errorf("a run asks for %s", address)
		}
		if cut {
			return nil, errors.New("the line is cut")
		}
		return (&net.Dialer{}).DialContext(ctx, "tcp", at.Listener.Addr().String())
	}, 5*time.Second)
	m := itThere{restic.New(there)}
	eng := &copies.Engine{Engine: restic.New(here), Door: door, Now: time.Now, Phone: func(context.Context) (copies.Machine, error) { return m, nil }}
	area := backup.Area{Name: "phone", Key: backup.NewSecret("test"), Reach: backup.Reach{Folder: filepath.Join(itFolder(t, "areas"), "phone")}}
	if err := eng.Init(t.Context(), area, nil); err != nil {
		t.Fatal(err)
	}
	from, to := itVolume(t, there, "itdoor-from", phoneFiles()), itVolume(t, there, "itdoor-to", nil)
	name := func(copied string) string {
		return remote.Volume{Machine: m.Address(), ID: "itdoor", Copy: copied}.String()
	}
	s, err := eng.Backup(t.Context(), area, backup.Source{Volume: name("from")}, []string{"popcan.format:3"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	itOurs(t, area.Reach.Folder)
	if _, err := eng.Check(t.Context(), area, 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := eng.Restore(t.Context(), area, s.ID, "", backup.Target{Volume: name("to")}, nil); err != nil {
		t.Fatal(err)
	}
	if got, want := to(), from(); len(want) == 0 || !slices.Equal(got, want) {
		t.Errorf("%q\nwant %q", got, want)
	}
	cut = true
	if _, err := eng.Backup(t.Context(), area, backup.Source{Volume: name("from")}, []string{"popcan.format:3"}, nil); !errors.Is(err, backup.ErrInterrupted) || !errors.Is(err, backup.ErrElsewhere) {
		t.Errorf("a line that stays cut: %v", err)
	}
	if l, err := eng.List(t.Context(), area); err != nil || len(l) != 1 {
		t.Errorf("%+v %v", l, err)
	}
	if n := itContainers(t, there) + itContainers(t, here); n != 0 {
		t.Errorf("%d containers stay", n)
	}
}
