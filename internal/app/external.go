package app

import (
	"context"
	"net"
	"net/netip"
	"os"
	"slices"

	"github.com/popcan-app/popcan/internal/agentcli"
	"github.com/popcan-app/popcan/internal/agentcli/antigravity"
	"github.com/popcan-app/popcan/internal/agentcli/claude"
	"github.com/popcan-app/popcan/internal/agentcli/codex"
	"github.com/popcan-app/popcan/internal/agentcli/copilot"
	"github.com/popcan-app/popcan/internal/agentcli/gateway"
	"github.com/popcan-app/popcan/internal/agentcli/host"
	"github.com/popcan-app/popcan/internal/agenttools/fetch"
	"github.com/popcan-app/popcan/internal/devices/docker"
	"github.com/popcan-app/popcan/internal/npmget"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/settings"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/toolbox"
)

// externalRegistry lists the agent CLIs of this build. A new one is an adapter package and a line here.
var externalRegistry = func() agentcli.Registry {
	return agentcli.Registry{claude.New(), antigravity.New(), codex.New(), copilot.New()}
}

func (a *App) externalAgents() (*host.Host, error) {
	gw := gateway.New(gateway.Options{Allow: publicOnly(net.InterfaceAddrs, a.customLAN), Log: a.Log, Version: Version})
	var rt agentcli.Runtime
	if a.Settings.Get(context.Background(), "devices.provider") != "fake" {
		self := ""
		if inContainer(os.Stat) {
			self, _ = os.Hostname()
		}
		owner, err := a.engineOwner(context.Background())
		if err != nil {
			return nil, err
		}
		rt = docker.NewAgents(owner, func(ctx context.Context) docker.Config {
			return docker.Config{Socket: a.Settings.Get(ctx, "docker.socket"), Self: self, Log: a.Log}
		})
	}
	packages := func(ctx context.Context) string { return a.Settings.Get(ctx, npmget.Registry) }
	return host.New(host.Options{Registry: externalRegistry(), Runtime: rt, Gateway: gw, Log: a.Log, Packages: packages, ShellImage: settings.ShellImage}), nil
}

func (a *App) customLAN() ([]netip.Prefix, error) {
	if a.Network == nil {
		return nil, nil
	}
	s, err := a.Network.Safety(context.Background())
	if err != nil {
		return nil, err
	}
	s.LAN = routing.LANCustom
	return s.LANPrefixes(nil), nil
}

// publicOnly refuses private addresses, every network the server itself is on, public ones included, and the owner's own LAN list.
func publicOnly(addrs func() ([]net.Addr, error), lan func() ([]netip.Prefix, error)) func(netip.Addr) bool {
	return func(a netip.Addr) bool {
		a = a.Unmap()
		if !a.IsValid() || fetch.PrivateAddr(a) {
			return false
		}
		list, err := addrs()
		if err != nil {
			return false
		}
		own, err := lan()
		if err != nil {
			return false
		}
		return !slices.ContainsFunc(append(ipNets(list), own...), func(p netip.Prefix) bool { return p.Contains(a) })
	}
}

// chatDrafts gives external agents the drafts of their chats as files.
type chatDrafts struct{ s *skills.Service }

func (d chatDrafts) Checkout(c toolbox.Caller, label string) host.Files {
	return d.s.Checkout(c.Skills(), label)
}

func (d chatDrafts) Discard(ctx context.Context, c toolbox.Caller) {
	_ = d.s.DiscardUnlessProposed(ctx, c.Skills())
}
