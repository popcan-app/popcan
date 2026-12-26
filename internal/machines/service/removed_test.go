package service

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/apptest"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/serverapps/run"
	"github.com/popcan-app/popcan/internal/serverapps/runtest"
	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

func (p *popcan) ask(a wire.AskRemoved) int {
	p.t.Helper()
	b, err := json.Marshal(a)
	if err != nil {
		p.t.Fatal(err)
	}
	res, err := http.Post(p.panel.URL+wire.RemovedPath, "application/json", bytes.NewReader(b))
	if err != nil {
		p.t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func TestALostMachineThatComesBackTurnsItsAppsOff(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n, clock := machinetest.NewNet(1), machinetest.NewClock()
	p := begin(t, n, mainAt, t.TempDir(), clock)
	m := joined(t, n, p)
	if _, err := p.PlacePhone(ctx, m.id); err != nil {
		t.Fatal(err)
	}
	p.make()
	if err := m.phone.Start(ctx, fleet.PhoneID); err != nil {
		t.Fatal(err)
	}
	_ = m.end()

	image := spec.Image{Source: "docker.io/example/web", Tag: "1", Digest: "sha256:0000000000000000000000000000000000000000000000000000000000000000"}
	apps := &apptest.Fake{Fake: runtest.NewFake(time.Now), Memory: 1 << 30, Disk: 2 << 30}
	s := run.Slot{Plan: runtest.Bench{Image: image}.Plan("demo", "1"), Placement: 1}
	for _, err := range []error{apps.Pull(ctx, []spec.Image{image}, nil), apps.Prepare(ctx, s), apps.Start(ctx, "demo", 1, 0)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	m.apps = apps

	main := p.me().key
	row, err := p.st.Q.MachineGet(ctx, m.id)
	if err != nil {
		t.Fatal(err)
	}
	stranger, err := machinetest.NewKey(t).AskRemoved(main.Public(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pretends := stranger
	if pretends.Key, err = wire.ParseKey(row.PublicKey); err != nil {
		t.Fatal(err)
	}
	if got := p.ask(pretends); got != http.StatusNotFound {
		t.Fatalf("a machine that belongs here: %d", got)
	}

	if _, err := p.Remove(ctx, m.id, true); err != nil {
		t.Fatal(err)
	}
	for what, a := range map[string]wire.AskRemoved{"a stranger": stranger, "somebody in its name": pretends} {
		if got := p.ask(a); got != http.StatusNotFound {
			t.Errorf("%s: %d", what, got)
		}
	}

	next := newMachine(t, n)
	if got, err := next.join(p.code().Command); err != nil || got.Machine == m.id {
		t.Fatalf("%+v %v", got, err)
	}
	m.run()
	until(t, "the app and the phone are off", func() bool {
		list, err := apps.State(ctx)
		d, gone := m.phone.Get(ctx, fleet.PhoneID)
		return err == nil && len(list) == 1 && list[0].State == run.Stopped && gone == nil && d.State == devices.Stopped
	})
	if got := p.server(next.id).State; got == machines.Leaving {
		t.Fatal("the new one leaves")
	}
}

func TestAMachineThatWasOnlyAwayKeepsItsApps(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	n := machinetest.NewNet(1)
	p := begin(t, n, mainAt, t.TempDir(), machinetest.NewClock())
	m := joined(t, n, p)
	if _, err := p.PlacePhone(ctx, m.id); err != nil {
		t.Fatal(err)
	}
	p.make()
	if err := m.phone.Start(ctx, fleet.PhoneID); err != nil {
		t.Fatal(err)
	}
	_ = m.end()
	m.run()
	until(t, "it works again", func() bool { return p.server(m.id).State == machines.Works })
	if d, err := m.phone.Get(ctx, fleet.PhoneID); err != nil || d.State != devices.Running {
		t.Fatalf("%+v %v", d, err)
	}
}
