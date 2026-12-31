package app

import (
	"context"
	"errors"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/asks"
	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/devices"
	"github.com/popcan-app/popcan/internal/devices/fake"
	"github.com/popcan-app/popcan/internal/egress"
	"github.com/popcan-app/popcan/internal/fleet"
	"github.com/popcan-app/popcan/internal/home/host"
	"github.com/popcan-app/popcan/internal/inbox"
	"github.com/popcan-app/popcan/internal/machines"
	"github.com/popcan-app/popcan/internal/machines/copies"
	"github.com/popcan-app/popcan/internal/machines/handover"
	"github.com/popcan-app/popcan/internal/machines/public"
	"github.com/popcan-app/popcan/internal/machines/remote"
	"github.com/popcan-app/popcan/internal/machines/service"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/reach"
	"github.com/popcan-app/popcan/internal/secrets/stash"
	"github.com/popcan-app/popcan/internal/serverapps"
	"github.com/popcan-app/popcan/internal/serverapps/carry"
)

const loginAsker = "phone-login:"

// machineSide is the machines beside this one. The service is always there; while the setting is off it opens nothing.
type machineSide struct {
	service *service.Service
	// lines are what the network of the phone needs of them, phone says which address the machine of the phone has for it.
	lines machines.Lines
	phone egress.AddrSource
	door  *copies.Door
	// move does the moves of the phone, crossed is told after one to another type of processor.
	move    *fleet.Mover
	main    *handover.Mover
	crossed chan struct{}
	// carry copies the phone in tests, nil for the containers.
	carry carry.Opener
	// around gives the fake phone containers in tests, and facts says there what this machine can do.
	around func(*fake.Provider) devices.Provider
	facts  func(context.Context) wire.Facts
	// trial is how long a phone that moved runs without a word in tests.
	trial time.Duration
	// places is held while the places of a lost server are taken over.
	places sync.Mutex
	// client and home are how others are reached and where this server is, in tests.
	client *http.Client
	home   string
	// notes are the backup places where main servers of this Popcan find each other.
	notes func() []service.NotePlace
	// digest is the image that runs here.
	digest func(context.Context) (string, error)
}

func (a *App) machineHTTP() *http.Client {
	if a.machines.client != nil {
		c := *a.machines.client
		return &c
	}
	return helperHTTP()
}

// serveMachines lets the phone's sidecar on another machine come to the ways out.
func serveMachines(ctx context.Context, lines machines.Lines, srv *egress.Server) {
	for {
		if l, err := lines.Egress(ctx); err == nil {
			stop := context.AfterFunc(ctx, func() { _ = l.Close() })
			_ = srv.Serve(l)
			stop()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(egress.UnboundRetry):
		}
	}
}

// egressAt is where the phone finds its ways out: at this server, or at the machine it is on.
type egressAt struct {
	lines      machines.Lines
	here, away egress.AddrSource
}

func (e egressAt) EgressAddr(ctx context.Context) (netip.Addr, error) {
	site, err := e.lines.Site(ctx)
	if err != nil && !errors.Is(err, machines.ErrNetworks) {
		return netip.Addr{}, err
	}
	switch {
	case site.Machine == "":
		return e.here.EgressAddr(ctx)
	case e.away == nil || site.Away:
		return netip.Addr{}, wire.ErrAway
	}
	return e.away.EgressAddr(ctx)
}

// phoneElsewhere lets eng work on the volumes of a phone on another machine, which comes to the areas through the tunnel.
func (a *App) phoneElsewhere(eng engine.Engine) (engine.Engine, error) {
	a.machines.door = copies.NewDoor(func(folder string) (int64, error) {
		_, free, err := host.OS{}.Statfs(folder)
		return int64(min(free, math.MaxInt64)), err
	}, a.Log)
	scratch := filepath.Join(a.Config.DataDir, "machine", "bring")
	return &copies.Engine{Engine: eng, Door: a.machines.door, Scratch: scratch, Now: time.Now, Phone: func(ctx context.Context) (copies.Machine, error) {
		at, err := a.machines.service.Place(ctx)
		if err != nil {
			return nil, err
		}
		m, ok := at.Volumes.(copies.Machine)
		if !ok {
			return nil, wire.ErrPlacement
		}
		return m, nil
	}}, os.RemoveAll(scratch)
}

func (a *App) machinesOn(ctx context.Context) bool {
	return a.Settings.Get(ctx, machines.Setting) == "true"
}

// wireMachines makes the service around the phone's provider on this machine.
func (a *App) wireMachines(ctx context.Context, phone devices.Provider) error {
	facts := a.machines.facts
	if facts == nil {
		facts = helperFacts(a.Config, devices.Fill(phone).EgressAddr)
	}
	o := service.Options{
		Store: a.Store, Secrets: stash.New(a.Surfaces.Stash), Dir: filepath.Join(a.Config.DataDir, "machine"), Phone: fleet.PhoneID,
		Here: remote.Place{Phone: phone, Free: func(context.Context) (int64, error) { return a.diskFree() }, Arch: runtime.GOARCH}, Facts: facts,
		Settings: func(ctx context.Context, device string) wire.PhoneSettings {
			return wire.PhoneSettings{Image: a.Settings.Get(ctx, "devices.image"), CA: string(a.deviceCA(ctx, device))}
		},
		Returned: func(machine string) {
			if m := a.serverSide.manager; m != nil {
				m.Returned(machine)
			}
		},
		On: a.machinesOn, AppsOn: a.serverAppsOn, Name: a.machineName, Addresses: a.machineAddresses, Version: Version,
		Title: func(ctx context.Context, entry string) string {
			e, err := a.Surfaces.Stash.Get(ctx, entry)
			if err != nil {
				return ""
			}
			return e.Name
		},
		Tell: func(ctx context.Context, title, body string) {
			if _, err := a.Surfaces.Inbox.Post(ctx, inbox.Message{Kind: inbox.KindInfo, Source: "system", Sender: "Servers", SenderKey: "system:servers", Title: title, Body: body, Push: inbox.PushServers}); err != nil {
				a.Log.Warn("a message about the servers was not kept", "error", err)
			}
		},
		DeletePhone: func(ctx context.Context) error {
			err := a.Fleet.Remove(ctx)
			if errors.Is(err, fleet.ErrAway) {
				return wire.ErrAway
			}
			return err
		},
		Room: func(ctx context.Context) (int, error) { return a.Network.ExitRoom(ctx) },
		Ask:  a.askLogin, Exit: wayOut().From, From: api.AddressOf, Log: a.Log,
	}
	if a.machines.door != nil {
		o.Copies = a.machines.door.Expects
	}
	if own, ok := phone.(interface {
		OwnDigest(ctx context.Context) (string, error)
	}); ok && a.machines.digest == nil {
		a.machines.digest = own.OwnDigest
	}
	o.Digest = a.machines.digest
	a.takesOver(&o)
	s, err := service.New(ctx, o)
	if err != nil {
		return err
	}
	a.closers = append(a.closers, s.Close)
	a.machines.service, a.machines.lines = s, s
	a.Surfaces.Asks.OnClosed(func(ctx context.Context, t asks.Ask) {
		l, ok := loginOf(t.Caller)
		if !ok || t.Status != asks.StatusAllowed && t.Status != asks.StatusDenied {
			return
		}
		if err := s.AnswerLogin(ctx, l, t.Status == asks.StatusAllowed); err != nil {
			a.Log.Warn("the answer about a login was not kept", "error", err)
		}
	})
	machines.Register(a.API, s, a.machinesOn, a.recentOwner)
	return nil
}

func (a *App) startMachines(ctx context.Context) {
	if ap := a.netApply.Load(); ap != nil {
		a.machines.service.UsedBy(ap)
	}
	a.Settings.Subscribe(func(key, _ string) {
		if key == machines.Setting || key == serverapps.Setting || key == "server.origin" {
			a.machines.service.Kick()
			a.mainStops(ctx)
		}
	})
	a.background(ctx, a.machines.service.Run)
	a.background(ctx, a.machines.move.Run)
	a.background(ctx, a.machines.main.Run)
	a.background(ctx, a.compileCrossed)
	a.background(ctx, func(ctx context.Context) {
		for {
			select {
			case <-ctx.Done():
				return
			case <-a.machines.service.Changed():
				a.Fleet.Look()
				a.machines.move.Look()
			}
		}
	})
	a.background(ctx, func(ctx context.Context) {
		l := a.machines.service.Backups()
		defer context.AfterFunc(ctx, func() { _ = l.Close() })()
		_ = a.machines.door.Serve(l)
	})
}

// mainStops ends a move of Popcan whose part was turned off, as far as that is still possible. It is undone once the part is
// on again.
func (a *App) mainStops(ctx context.Context) {
	if a.machinesOn(ctx) {
		return
	}
	if _, err := a.machines.main.Stop(context.WithoutCancel(ctx)); err != nil && !errors.Is(err, machines.ErrNoWay) {
		a.Log.Warn("the move of Popcan does not stop", "error", err)
	}
}

// joinedMachines says whether another machine belongs to this Popcan, whatever the switch says.
func (a *App) joinedMachines(ctx context.Context) (bool, error) {
	list, err := a.Store.Q.MachineList(ctx)
	return len(list) > 1, err
}

// machineName is not the name of Popcan, which moves on and leaves this machine behind.
func (a *App) machineName(context.Context) string { return "Server 1" }

// machineAddresses are the panel's own address and the UDP port at the same names. Where that port is closed the panel's
// address carries the tunnel as well.
func (a *App) machineAddresses(ctx context.Context) wire.Addresses {
	out := wire.Addresses{Panel: strings.TrimRight(a.origin(ctx), "/")}
	here := a.machineAtHome(ctx)
	if out.Panel == "" {
		out.Panel = here
	}
	for _, at := range []string{out.Panel, here} {
		u, err := url.Parse(at)
		if err != nil || u.Hostname() == "" {
			continue
		}
		if udp := net.JoinHostPort(u.Hostname(), strconv.Itoa(service.Port)); len(out.UDP) == 0 || out.UDP[0] != udp {
			out.UDP = append(out.UDP, udp)
		}
	}
	return out
}

// machineAtHome is where others in the home network reach the panel, or nothing.
func (a *App) machineAtHome(ctx context.Context) string {
	if a.machines.home != "" {
		return a.machines.home
	}
	if u, ok := writtenAddress(config.AddressFile); ok {
		return u
	}
	p := a.place(ctx)
	if p.Listens != reach.ListensNetwork || inContainer(os.Stat) {
		return ""
	}
	if p.Host == "" {
		ip := routedIP()
		if !ip.IsValid() {
			return ""
		}
		p.Host = ip.String()
	}
	return "http://" + net.JoinHostPort(p.Host, strconv.Itoa(p.Port))
}

func (a *App) askLogin(ctx context.Context, l service.Login) error {
	title := "a login"
	if e, err := a.Surfaces.Stash.Get(ctx, l.Entry); err == nil {
		title = e.Name
	}
	_, err := a.Surfaces.Asks.Request(ctx, asks.Caller{Key: loginAsker + l.Machine + ":" + l.Entry + ":" + l.Target, Label: "Phone", OnlyOwner: true, Own: true}, asks.Request{
		Kind: asks.KindConfirm, Title: "Fill in " + title + " on the phone?",
		Body: "The phone runs on another server, which then gets this login for " + l.Target + ". After your yes choose the login on the phone again.",
	})
	return err
}

func loginOf(caller string) (service.Login, bool) {
	rest, ok := strings.CutPrefix(caller, loginAsker)
	p := strings.SplitN(rest, ":", 3)
	if !ok || len(p) != 3 {
		return service.Login{}, false
	}
	return service.Login{Machine: p[0], Entry: p[1], Target: p[2]}, true
}

// wayOut is this machine as an exit. Its own public addresses stay closed: no firewall in front of it sees a connection from the inside.
func wayOut() *public.Way {
	return public.New(public.Options{Closed: ownAddresses(config.AddressesFile)})
}
