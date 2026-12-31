package app

import (
	"context"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/api"
	"github.com/popcan-app/popcan/internal/config"
	appdoor "github.com/popcan-app/popcan/internal/door"
	"github.com/popcan-app/popcan/internal/reach"
	"github.com/popcan-app/popcan/internal/store/db"
)

// appsHome answers where apps have ports of their own: at the address of the panel in the home network, over http.
type appsHome struct {
	a *App

	mu    sync.Mutex
	known bool
	until time.Time
	panel reach.Place
	ports config.AppPorts
}

// ground is what the machine gives this server. It stays the same as long as the container does.
func (h *appsHome) ground(ctx context.Context) (panel reach.Place, ports config.AppPorts) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.known || time.Now().Before(h.until) {
		return h.panel, h.ports
	}
	ctx = context.WithoutCancel(ctx)
	h.panel = h.a.place(ctx)
	h.ports = config.ReadAppPorts(filepath.Join(filepath.Dir(h.a.here.file), filepath.Base(config.AppPortsFile)))
	if own, err := h.a.ownContainer(ctx); err == nil && !own.HostNetwork && len(own.Ports[config.FirstAppPort]) == 0 {
		h.ports.Open = false
	}
	h.known, h.until = h.panel.Listens != reach.ListensUnknown, time.Now().Add(hereAgain)
	return h.panel, h.ports
}

// address is where the panel opens for whoever does not say so by asking.
func (h *appsHome) address(ctx context.Context) *url.URL {
	at := h.a.origin(ctx)
	if at == "" {
		at = localAddress(h.a.Config.Listen, h.a.here.file, inContainer(os.Stat), routedIP)
	}
	u, err := url.Parse(at)
	if err != nil {
		return &url.URL{}
	}
	return u
}

func (h *appsHome) now(ctx context.Context) appdoor.Home {
	panel, ports := h.ground(ctx)
	at := h.address(ctx)
	name := api.HostName(at.Host)
	if set := h.a.origin(ctx); set != "" {
		_, err := netip.ParseAddr(name)
		if at.Scheme != "http" || onlyHere(name) || err != nil && !appdoor.HomeName(name) {
			return appdoor.Home{}
		}
	} else if written, _ := writtenAddress(h.a.here.file); onlyHere(api.NameOf(written)) || panel.Listens == reach.ListensServer {
		return appdoor.Home{}
	}
	out := appdoor.Home{On: true, Closed: !ports.Open, Taken: ports.Taken}
	if ip, err := netip.ParseAddr(name); err == nil && !ip.IsUnspecified() && !appdoor.HomeAddress(ip) {
		out.Public = true
		return out
	}
	if r := api.RequestFrom(ctx); r.Host != "" {
		if name = api.HostName(r.Host); r.Secure {
			return out
		}
	} else if name == "localhost" {
		return out
	}
	if !out.Closed && appdoor.HomeName(name) {
		out.Host = name
	}
	return out
}

func onlyHere(name string) bool {
	ip, err := netip.ParseAddr(name)
	return name == "localhost" || err == nil && ip.IsLoopback()
}

func (h *appsHome) panelPort(ctx context.Context) int {
	at := h.address(ctx)
	port, err := strconv.Atoi(at.Port())
	if err != nil && at.Scheme == "http" {
		return 80
	}
	return port
}

// portsNow says how apps open at ports, and what keeps them shut.
func (a *App) portsNow(ctx context.Context, out *reach.AppsNow, list []db.ServerApp) error {
	h := a.serverSide.names.Home(ctx)
	if h.Host != "" {
		used := map[int64]bool{}
		for _, r := range list {
			used[r.Port] = true
		}
		pages, err := a.Store.Q.PagePorts(ctx)
		if err != nil {
			return err
		}
		for _, x := range pages {
			used[x.Port] = true
		}
		for n := config.FirstAppPort; n <= config.LastAppPort; n++ {
			if !used[int64(n)] {
				out.Example = "http://" + net.JoinHostPort(h.Host, strconv.Itoa(n))
				break
			}
		}
		return nil
	}
	if h.Closed {
		out.Problems, out.Used = append(out.Problems, reach.NoPorts), h.Taken
		return nil
	}
	out.Problems = append(out.Problems, reach.NoSafety)
	return nil
}
