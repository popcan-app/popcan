package docker

import (
	"context"
	"net/http"
	"net/netip"
	"net/url"

	"github.com/popcan-app/popcan/internal/devices"
)

type networkInfo struct {
	IPAM struct {
		Config []struct {
			Gateway string `json:"Gateway"`
		} `json:"Config"`
	} `json:"IPAM"`
}

func (p *Provider) EgressAddr(ctx context.Context) (netip.Addr, error) {
	c, e := p.config(ctx)
	if c.Self != "" {
		var ci containerInfo
		if err := e.do(ctx, http.MethodGet, "/containers/"+url.PathEscape(c.Self)+"/json", nil, nil, &ci); err != nil {
			return netip.Addr{}, mapErr(err)
		}
		if n, ok := ci.NetworkSettings.Networks[c.Network]; ok {
			if a, err := netip.ParseAddr(n.IPAddress); err == nil && a.Unmap().IsGlobalUnicast() {
				return a.Unmap(), nil
			}
		}
		return netip.Addr{}, devices.ErrUnavailable
	}
	var ni networkInfo
	if err := e.do(ctx, http.MethodGet, "/networks/"+url.PathEscape(c.Network), nil, nil, &ni); err != nil {
		return netip.Addr{}, mapErr(err)
	}
	for _, cfg := range ni.IPAM.Config {
		if a, err := netip.ParseAddr(cfg.Gateway); err == nil && a.Unmap().IsGlobalUnicast() {
			return a.Unmap(), nil
		}
	}
	return netip.Addr{}, devices.ErrUnavailable
}
