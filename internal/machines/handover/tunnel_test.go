package handover

import (
	"context"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/machinetest"
	"github.com/popcan-app/popcan/internal/machines/role"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal(what, "did not come")
}

// TestTheRoleGoesOverThroughTheTunnel has the real helper at one end of a real tunnel and the standing server at the other.
func TestTheRoleGoesOverThroughTheTunnel(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	old, heir := w.boxes[home], w.boxes[attic]
	n, at := machinetest.NewNet(1), netip.MustParseAddrPort("192.0.2.1:20001")
	key, own := machinetest.NewKey(t), machinetest.NewKey(t)
	term := w.key.Prove(1000, home)
	must(t, writeNote(filepath.Join(heir.machine(), "main.json"), bond{Key: key.Open(), Joined: wire.Joined{
		Machine: attic, Name: "Attic", Address: heir.address, Main: w.key.Public(), Term: term, UDP: []string{at.String()},
	}}))
	const job = "sjob_aaaaaaaaaaaaaaaa"
	succ := &Successor{
		Data: heir.data, Dir: heir.machine(), Wishes: heir.wishes(), Server: true, Digest: func(context.Context) (string, error) { return digest, nil },
		Addresses: func() wire.Addresses {
			return wire.Addresses{Panel: "http://10.0.0.2:8080", UDP: []string{"10.0.0.2:20001"}}
		},
		Look: func(context.Context, string) error { return nil },
	}
	must(t, succ.Ground(t.Context(), wire.MainGrounds{Job: job, Digest: digest}))
	ctx, stop := context.WithCancel(t.Context())
	over := make(chan error, 1)
	phone := fake.New(nil)
	t.Cleanup(func() { _ = phone.Close() })
	go func() {
		over <- helper.Run(ctx, helper.Options{
			Dir: heir.machine(), Wishes: heir.wishes(), Phone: devices.Fill(phone), Open: helper.Through(link.HelperOptions{Bind: n.Bind(netip.MustParseAddrPort("192.0.2.2:20001"))}),
			Facts: func(context.Context) wire.Facts { return wire.Facts{Protocol: wire.Protocol} }, HTTP: http.DefaultClient, Main: succ,
			Heard: func(x wire.Term) error { return Heard(heir.machine(), x, time.Now()) },
		})
	}()
	t.Cleanup(func() {
		stop()
		<-over
	})

	must(t, writePlan(old.machine(), plan{Job: job, Peer: key.Public(), Own: own.Open(), Name: "Home", To: "Attic", Phone: "phone", Placement: 3, Data: Data{Was: home, To: attic, Address: heir.address.String(), Term: term, Keep: true}}))
	must(t, role.Change(old.machine(), role.Role{State: role.Frozen, Job: job}, false, time.Now()))
	o := &Old{Data: old.data, Dir: old.machine(), pause: 50 * time.Millisecond, Link: link.MainOptions{Port: at.Port(), Bind: n.Bind(at)}}
	if err := o.Freeze(t.Context()); err != nil {
		t.Fatal(err)
	}
	r, err := role.Read(old.machine())
	if err != nil || r.State != role.Given || r.To != attic || r.Panel != "http://10.0.0.2:8080" || !w.key.Proves(r.Term) || r.Term.Number <= term.Number {
		t.Fatalf("%+v %v", r, err)
	}
	if got, err := os.ReadFile(filepath.Join(heir.data, Coming, "repo", "HEAD")); err != nil || len(got) != 300_000 {
		t.Fatal(len(got), err)
	}
	gives, enough := context.WithCancel(t.Context())
	gave := make(chan error, 1)
	go func() { gave <- o.Give(gives) }()
	eventually(t, "the new main server", func() bool {
		r, err := role.Read(heir.machine())
		return err == nil && r.State == role.Begun
	})
	enough()
	<-gave
	if Self(old.machine()) != home {
		t.Error("the old server does not know its name as a helper")
	}
	var p placed
	if err := readNote(filepath.Join(old.machine(), "placed.json"), &p); err != nil || p != (placed{"phone", 3}) {
		t.Errorf("%+v %v", p, err)
	}
}
