package app

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"time"

	"github.com/popcan-app/popcan/internal/config"
	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/doctor"
	"github.com/popcan-app/popcan/internal/home/host"
	"github.com/popcan-app/popcan/internal/machines/helper"
	"github.com/popcan-app/popcan/internal/machines/wire"
)

const joinWait = 2 * time.Minute

func helperPhone(log *slog.Logger) *docker.Provider {
	self := ""
	if inContainer(os.Stat) {
		self, _ = os.Hostname()
	}
	return docker.New(func(ctx context.Context) docker.Config {
		s := helper.Settings(ctx)
		return docker.Config{Image: s.Image, Self: self, Log: log, CA: func(context.Context, string) []byte { return []byte(s.CA) }}
	}, time.Now)
}

func helperFacts(cfg config.Config, egress func(context.Context) (netip.Addr, error)) func(context.Context) wire.Facts {
	guard := localGuard(net.InterfaceAddrs, egress)
	lan := hostLAN(inContainer(os.Stat), systemIfaces, guard)
	return helper.Machine{
		Version: Version, Data: cfg.DataDir, Probe: host.OS{},
		Checks:   func() []doctor.Result { return doctor.Evaluate(doctor.Host()) },
		Networks: func(ctx context.Context) wire.Networks { return wire.Networks{Guard: guard(ctx), Home: lan(ctx)} },
	}.Facts
}

func machineDir(cfg config.Config) string { return filepath.Join(cfg.DataDir, "machine") }

func wishesDir(cfg config.Config) string { return filepath.Join(cfg.DataDir, "host") }

// RunHelper is all of `popcan helper`. A machine without a bond waits, so that its container stays until it joins.
func RunHelper(ctx context.Context, cfg config.Config, open helper.Open, log *slog.Logger) error {
	phone := helperPhone(log)
	err := helper.Run(ctx, helper.Options{
		Dir: machineDir(cfg), Wishes: wishesDir(cfg), Phone: phone, Open: open, Facts: helperFacts(cfg, phone.EgressAddr), Log: log,
	})
	if !errors.Is(err, helper.ErrNotJoined) && !errors.Is(err, helper.ErrLeft) {
		return err
	}
	log.Info("waiting", "for", "popcan-join", "why", err)
	<-ctx.Done()
	return nil
}

// JoinAsHelper answers the name the Popcan gave this machine.
func JoinAsHelper(ctx context.Context, cfg config.Config, open helper.Open, address, code string) (string, error) {
	ctx, stop := context.WithTimeout(ctx, joinWait)
	defer stop()
	got, err := helper.Join(ctx, helper.Joining{
		Dir: machineDir(cfg), Wishes: wishesDir(cfg), Open: open, Facts: helperFacts(cfg, helperPhone(slog.New(slog.DiscardHandler)).EgressAddr), HTTP: &http.Client{},
	}, address, code)
	return got.Name, err
}
