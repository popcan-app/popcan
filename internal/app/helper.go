package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/backup/engine"
	"github.com/popcan-app/popcan/internal/backup/engine/restic"
	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/dialguard"
	"github.com/popcan-app/popcan/internal/doctor"
	"github.com/popcan-app/popcan/internal/home/host"
	"github.com/popcan-app/popcan/internal/machines/handover"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/link"
	"github.com/popcan-app/popcan/internal/machines/role"
	"github.com/popcan-app/popcan/internal/machines/service"
	"github.com/popcan-app/popcan/internal/machines/shelf"
	"github.com/popcan-app/popcan/internal/machines/wire"
	"github.com/popcan-app/popcan/internal/release/signed"
	"github.com/popcan-app/popcan/internal/serverapps"
)

const joinWait = 2 * time.Minute

var errHelperAddress = errors.New("this address is not one a panel can have")

// helperHTTP goes to the panel, which may be on the internet, at home or on this machine.
func helperHTTP() *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second, Control: dialguard.Home.Control(errHelperAddress)}
	return &http.Client{Transport: &http.Transport{DialContext: d.DialContext, TLSHandshakeTimeout: 10 * time.Second, IdleConnTimeout: time.Minute, MaxResponseHeaderBytes: 16 << 10}}
}

// helperAway is how long the line may be cut while the phone is backed up or brought back.
const helperAway = engine.LineAway

// phoneDir keeps what a move of the phone needs on this machine.
func phoneDir(cfg config.Config) string { return filepath.Join(cfg.DataDir, "phone") }

func helperPhone(cfg config.Config, log *slog.Logger) *docker.Provider {
	return docker.New(helperConfig(cfg, log), time.Now)
}

func helperConfig(cfg config.Config, log *slog.Logger) func(context.Context) docker.Config {
	self := ""
	if inContainer(os.Stat) {
		self, _ = os.Hostname()
	}
	find := finder(signed.New(serverapps.NewRegistry(), Version), log)
	return func(ctx context.Context) docker.Config {
		s := helper.Settings(ctx)
		return docker.Config{Image: s.Image, Self: self, Dir: phoneDir(cfg), Keeps: true, Log: log, Find: find, CA: func(context.Context, string) []byte { return []byte(s.CA) }}
	}
}

func helperFacts(cfg config.Config, egress func(context.Context) (netip.Addr, error)) func(context.Context) wire.Facts {
	guard := localGuard(net.InterfaceAddrs, egress)
	lan := hostLAN(inContainer(os.Stat), systemIfaces, guard, ownAddresses(config.AddressesFile))
	return helper.Machine{
		Version: Version, Data: cfg.DataDir, Probe: host.OS{},
		Checks: func() []doctor.Result { return doctor.Evaluate(doctor.Host()) },
		Port:   func() int { return portOf(standsAt().Panel) },
		Networks: func(ctx context.Context) wire.Networks {
			// Half an answer would replace the whole one the main machine keeps.
			g := guard(ctx)
			if len(g) == 0 {
				return wire.Networks{}
			}
			return wire.Networks{Guard: g, Home: lan(ctx)}
		},
	}.Facts
}

func machineDir(cfg config.Config) string { return filepath.Join(cfg.DataDir, "machine") }

func wishesDir(cfg config.Config) string { return filepath.Join(cfg.DataDir, "host") }

// RunHelper is all of `popcan helper`. A machine without a bond waits, so that its container stays until it joins.
func RunHelper(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	r, err := role.Read(machineDir(cfg))
	if err != nil {
		return err
	}
	if r.State != role.Main && r.State != role.Waits {
		return fmt.Errorf("a machine with the role %q needs the container of a server: %w", r.State, role.ErrNext)
	}
	return runHelper(ctx, cfg, log, false)
}

func runHelper(ctx context.Context, cfg config.Config, log *slog.Logger, server bool) error {
	phone, runner := helperPhone(cfg, log), docker.NewBackups("helper", helperConfig(cfg, log))
	// Before anything else: a phone whose trial is over must not run beside the one of the other machine.
	var watch sync.WaitGroup
	defer watch.Wait()
	watching, stop := context.WithCancel(ctx)
	defer stop()
	watch.Go(func() { phone.WatchTrials(watching) })
	watch.Go(func() { phone.WatchSwap(watching) })
	if err := runner.Sweep(ctx); err != nil {
		log.Warn("containers of an earlier backup may still run", "err", err)
	}
	apps, lost := helperApps(cfg, log)
	err := helper.Run(ctx, helper.Options{
		Dir: machineDir(cfg), Wishes: wishesDir(cfg), Phone: phone, Apps: apps, AppsLost: lost, Backups: func(dial helper.Dial) engine.Engine { return restic.New(runner.Through(dial, helperAway)) }, Open: helper.Through(link.HelperOptions{HTTP: helperHTTP(), Log: log, Around: mainsAround(helperHTTP(), func() string { return standsAt().Panel })}), Facts: helperFacts(cfg, phone.EgressAddr), HTTP: helperHTTP(), Public: wayOut(), Log: log,
		Main:  &handover.Successor{Data: cfg.DataDir, Dir: machineDir(cfg), Wishes: wishesDir(cfg), Digest: phone.OwnDigest, Server: server, Addresses: standsAt, Look: looks},
		Shelf: shelfHere(cfg, log),
		Heard: func(t wire.Term) error { return handover.Heard(machineDir(cfg), t, time.Now()) },
	})
	if !errors.Is(err, helper.ErrNotJoined) && !errors.Is(err, helper.ErrLeft) {
		return err
	}
	log.Info("waiting", "for", "popcan-join", "why", err)
	<-ctx.Done()
	return nil
}

func shelfHere(cfg config.Config, log *slog.Logger) *shelf.Server {
	return shelf.New(filepath.Join(cfg.DataDir, "shelf"), func(folder string) (total, free int64, err error) {
		t, f, err := host.OS{}.Statfs(folder)
		return int64(min(t, math.MaxInt64)), int64(min(f, math.MaxInt64)), err
	}, time.Now, log)
}

// ExportShelf writes the backups of others that lie here into an empty folder. A new server finds them there as on a disk.
func ExportShelf(ctx context.Context, cfg config.Config, to string, deleted bool) (files int, err error) {
	return shelfHere(cfg, slog.New(slog.DiscardHandler)).Export(ctx, to, deleted)
}

// AllowShelf lets a machine with a shelf become the main one within a day.
func AllowShelf(cfg config.Config) error {
	return shelfHere(cfg, slog.New(slog.DiscardHandler)).Allow()
}

// HelperAddress is for a machine that does not find its Popcan any more.
func HelperAddress(cfg config.Config, address string) error {
	return helper.Address(machineDir(cfg), address, service.Port)
}

// JoinAsHelper answers the name the Popcan gave this machine.
func JoinAsHelper(ctx context.Context, cfg config.Config, address, code string, deletePhone bool) (string, error) {
	ctx, stop := context.WithTimeout(ctx, joinWait)
	defer stop()
	client, phone := helperHTTP(), helperPhone(cfg, slog.New(slog.DiscardHandler))
	got, err := helper.Join(ctx, helper.Joining{
		Dir: machineDir(cfg), Wishes: wishesDir(cfg), Open: helper.Through(link.HelperOptions{HTTP: client}), Facts: helperFacts(cfg, phone.EgressAddr), HTTP: client,
		Phone: phone, DeletePhone: deletePhone,
	}, address, code)
	if err != nil {
		return "", err
	}
	return got.Name, handover.Retire(cfg.DataDir, machineDir(cfg), wishesDir(cfg), time.Now())
}
