package docker

import (
	"context"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/devices"
)

// Own reads how the container of this server was made.
func (p *Provider) Own(ctx context.Context) (devices.Own, error) {
	c, e := p.config(ctx)
	if c.Self == "" {
		return devices.Own{}, devices.ErrNotFound
	}
	ci, err := p.inspect(ctx, e, c.Self)
	if err != nil {
		return devices.Own{}, err
	}
	hc := ci.HostConfig
	own := devices.Own{
		Restarts:    hc.RestartPolicy.Name == "always" || hc.RestartPolicy.Name == "unless-stopped",
		HostNetwork: hc.NetworkMode == "host", Ports: map[int][]netip.AddrPort{},
	}
	for name, binds := range hc.PortBindings {
		inside, err := strconv.Atoi(strings.TrimSuffix(name, "/tcp"))
		if err != nil {
			continue
		}
		for _, b := range binds {
			port, err := strconv.ParseUint(b.HostPort, 10, 16)
			if err != nil {
				continue
			}
			ip, err := netip.ParseAddr(b.HostIP)
			if err != nil {
				ip = netip.IPv4Unspecified()
			}
			own.Ports[inside] = append(own.Ports[inside], netip.AddrPortFrom(ip, uint16(port)))
		}
	}
	return own, nil
}

const ownRepo = "ghcr.io/popcan-app/popcan"

// OwnDigest names the published image this server runs. One that was built here has none.
func (p *Provider) OwnDigest(ctx context.Context) (string, error) {
	c, e := p.config(ctx)
	if c.Self == "" {
		return "", devices.ErrNotFound
	}
	ci, err := p.inspect(ctx, e, c.Self)
	if err != nil {
		return "", err
	}
	var img imageInfo
	if err := e.do(ctx, http.MethodGet, "/images/"+url.PathEscape(ci.ImageID)+"/json", nil, nil, &img); err != nil {
		return "", mapErr(err)
	}
	var own []string
	for _, d := range img.RepoDigests {
		if digest, ok := strings.CutPrefix(d, ownRepo+"@"); ok {
			own = append(own, digest)
		}
	}
	if len(own) > 1 {
		// Podman also names the image of this processor alone, which a machine with another one cannot run.
		var here struct{ Digest string }
		if err := e.do(ctx, http.MethodGet, "/libpod/images/"+url.PathEscape(ci.ImageID)+"/json", nil, nil, &here); err != nil {
			return "", mapErr(err)
		}
		own = slices.DeleteFunc(own, func(d string) bool { return d == here.Digest })
	}
	if len(own) == 0 {
		return "", devices.ErrNotFound
	}
	return own[0], nil
}
