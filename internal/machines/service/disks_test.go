package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

func TestTheDisksOfAnotherMachine(t *testing.T) {
	t.Parallel()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := newMachine(t, n)
	facts := fits
	facts.Disks = &wire.Disks{Boot: "0123456789abcdef", At: 1000, Kind: "pc"}
	m.facts.Store(&facts)
	if _, err := m.join(p.code().Command); err != nil {
		t.Fatal(err)
	}
	m.run()
	said := func() SystemAt {
		all, err := p.Systems(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range all {
			if x.ID == m.id {
				return x
			}
		}
		return SystemAt{}
	}
	until(t, "the machine tells of its disks", func() bool { return p.server(m.id).State == machines.Works && said().Disks != nil })
	if x := said(); x.Disks.Boot != facts.Disks.Boot || x.Disk != fits.Disk || x.DiskFree != fits.DiskFree {
		t.Errorf("%+v", x)
	}
	if err := p.TellDisks(t.Context(), "m_nobody", wire.DiskWish{Do: wire.DiskLook, Number: 7}); err == nil {
		t.Error("an order for no machine")
	}
	if err := p.TellDisks(t.Context(), m.id, wire.DiskWish{Do: wire.DiskLook, Number: 7}); err != nil {
		t.Fatal(err)
	}
	if d := said().Disks; d.Number != 7 || d.Ended != "" {
		t.Errorf("right after the order %+v", d)
	}
	wish := ""
	until(t, "root there has the order", func() bool {
		b, _ := os.ReadFile(filepath.Join(m.wishes, "disks"))
		wish = strings.TrimSpace(string(b))
		return wish != ""
	})
	if wish != "look 7" {
		t.Errorf("%q", wish)
	}
	// The clock stands still, so nothing but the open order makes the main server ask again.
	next := facts
	next.Disks = &wire.Disks{Boot: facts.Disks.Boot, At: 1001, Kind: "pc", Did: wire.DiskLook, Number: 7, Ended: "ok", EndedAt: 1001}
	time.Sleep(300 * time.Millisecond)
	m.facts.Store(&next)
	until(t, "the end of the order is heard", func() bool { return said().Disks.Ended == "ok" })

	p.cut(n, true)
	until(t, "the machine is away", func() bool { clock.Advance(time.Second); return said().State == "away" })
	if err := p.TellDisks(t.Context(), m.id, wire.DiskWish{Do: wire.DiskLook, Number: 8}); !errors.Is(err, wire.ErrAway) {
		t.Errorf("an order for a machine that is away: %v", err)
	}
	if said().Disks == nil {
		t.Error("what it said last is forgotten")
	}
}
