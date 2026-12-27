package app

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/popcan-app/popcan/internal/machines"
)

const (
	aroundWait  = 1500 * time.Millisecond
	aroundOnce  = 32
	aroundPorts = 2
)

// aroundHome are the addresses of the home network where a panel may stand that is none of the known ones: each of the 254
// beside a known panel or beside this machine, at the ports the panel had. A name leads to the panel by itself.
func aroundHome(known []string, own string) []netip.AddrPort {
	var nets []netip.Prefix
	var ports []uint16
	var not []netip.AddrPort
	place := func(at string, port bool) {
		u, err := url.Parse(at)
		if err != nil || u.Scheme != "http" {
			return
		}
		ip, err := netip.ParseAddr(u.Hostname())
		if err != nil || !ip.Is4() || !ip.IsPrivate() {
			return
		}
		n, _ := strconv.ParseUint(u.Port(), 10, 16)
		if n == 0 {
			n = 80
		}
		not = append(not, netip.AddrPortFrom(ip, uint16(n)))
		if p := netip.PrefixFrom(ip, 24).Masked(); !slices.Contains(nets, p) {
			nets = append(nets, p)
		}
		if port && len(ports) < aroundPorts && !slices.Contains(ports, uint16(n)) {
			ports = append(ports, uint16(n))
		}
	}
	for _, at := range known {
		place(at, true)
	}
	if len(ports) == 0 {
		return nil
	}
	place(own, false)
	var out []netip.AddrPort
	for _, p := range nets {
		b := p.Addr().As4()
		for last := byte(1); last < 255; last++ {
			b[3] = last
			for _, port := range ports {
				if at := netip.AddrPortFrom(netip.AddrFrom4(b), port); !slices.Contains(not, at) {
					out = append(out, at)
				}
			}
		}
	}
	return out
}

// mainsAround finds the main servers in the home network. Any of them may be somebody else's: the tunnel asks for the key.
func mainsAround(client *http.Client, own func() string) func(ctx context.Context, known []string) []string {
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return func(ctx context.Context, known []string) []string {
		var mu sync.Mutex
		var out []string
		var all sync.WaitGroup
		slots := make(chan struct{}, aroundOnce)
		for _, at := range aroundHome(known, own()) {
			slots <- struct{}{}
			all.Go(func() {
				defer func() { <-slots }()
				panel := "http://" + net.JoinHostPort(at.Addr().String(), strconv.Itoa(int(at.Port())))
				if !isMain(ctx, &c, panel) {
					return
				}
				mu.Lock()
				defer mu.Unlock()
				out = append(out, panel)
			})
		}
		all.Wait()
		slices.Sort(out)
		return out
	}
}

// isMain leaves out a server that was only made from a backup, so that one that is tried out gets no helpers.
func isMain(ctx context.Context, client *http.Client, panel string) bool {
	ctx, stop := context.WithTimeout(ctx, aroundWait)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, panel+machines.AsidePath, nil)
	if err != nil {
		return false
	}
	req.Close = true
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = res.Body.Close() }()
	var said machines.MainAside
	err = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&said)
	return err == nil && res.StatusCode == http.StatusOK && said.State == "main" && said.Code != machines.AsideRestored
}
