package netapply_test

import (
	"slices"
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/deviceapi/deviceapitest"
	"github.com/popcan-app/popcan/internal/netapply"
	"github.com/popcan-app/popcan/internal/network"
	"github.com/popcan-app/popcan/internal/routing"
)

func TestDeclaredExits(t *testing.T) {
	const shop, tv, off = "com.example.shop", "com.example.tv", "com.example.off"
	e := newEnv(t, allFeatures, []deviceapi.NetUID{{UID: 10100, Packages: []string{shop}}, {UID: 10101, Packages: []string{tv}}, {UID: 10102, Packages: []string{off}}}, deviceapi.NetAvailable{Redirect: true, DNS: true})
	ctx := t.Context()
	cert, _, err := e.n.CAPEM(ctx)
	if err != nil {
		t.Fatal(err)
	}
	boot, _ := deviceapitest.BootCA(cert)
	e.srv().Update(func(st *deviceapitest.State) { st.CAs = append(st.CAs, boot) })
	wishes := map[string]netapply.Wish{
		shop:     {Wish: routing.Wish{Country: "DE", Otherwise: "wait"}, Private: true},
		tv:       {Wish: routing.Wish{Country: "FR", Otherwise: "direct"}},
		off:      {Wish: routing.Wish{Offline: true}},
		"../bad": {Wish: routing.Wish{Offline: true}},
	}
	e.o.Declared = func() map[string]netapply.Wish { return wishes }
	a := netapply.New(e.o)
	plan := func() (map[string]string, map[string]bool) {
		t.Helper()
		if err := a.Apply(ctx); err != nil {
			t.Fatal(err)
		}
		exit, strict := map[string]string{}, map[string]bool{}
		for _, x := range e.sc.last().Apps {
			exit[x.Package], strict[x.Package] = x.Exit, x.Strict
		}
		return exit, strict
	}
	exit, strict := plan()
	if exit[shop] != routing.ExitBlock || !strict[shop] || exit[tv] != routing.ExitDirect || strict[tv] || exit[off] != routing.ExitBlock || len(exit) != 3 {
		t.Fatalf("without an exit: %v %v", exit, strict)
	}
	if c, err := a.Choices(ctx); err != nil || c[shop].State != routing.ChosenWaiting || c[tv].State != routing.ChosenDirect {
		t.Fatalf("%+v %v", c, err)
	}
	id := e.exit(t)
	if _, err := e.n.ChangeExit(ctx, id, network.ExitChange{Country: new("DE")}); err != nil {
		t.Fatal(err)
	}
	if exit, strict = plan(); exit[shop] != id || !strict[shop] {
		t.Fatalf("with an exit: %v %v", exit, strict)
	}
	if !slices.Contains(e.sc.last().Mitm.Never, shop) {
		t.Error("the traffic of an app that asked to be left alone may be decrypted")
	}
	if err := e.n.SetAppExit(ctx, off, routing.ExitDirect); err != nil {
		t.Fatal(err)
	}
	if err := e.n.SetAppExit(ctx, shop, routing.ExitDirect); err != nil {
		t.Fatal(err)
	}
	if exit, strict = plan(); exit[off] != routing.ExitDirect || exit[shop] != routing.ExitDirect || strict[off] || strict[shop] {
		t.Fatalf("the owner's choice lost: %v %v", exit, strict)
	}
	wishes = nil
	if exit, _ = plan(); len(exit) != 2 {
		t.Fatalf("a wish outlived its skill: %v", exit)
	}
}
