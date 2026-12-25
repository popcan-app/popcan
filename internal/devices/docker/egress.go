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

func (p *Provider) joinSelf(ctx context.Context, c Config, e *engine) error {
	return e.do(ctx, http.MethodPost, "/networks/"+url.PathEscape(c.Network)+"/connect", nil, map[string]string{"Container": c.Self}, nil)
}

func (p *Provider) selfAddr(ctx context.Context, c Config, e *engine) (netip.Addr, error) {
	ci, err := p.inspect(ctx, e, c.Self)
	if err != nil {
		return netip.Addr{}, err
	}
	a, err := netip.ParseAddr(ci.NetworkSettings.Networks[c.Network].IPAddress)
	if err == nil && a.Unmap().IsGlobalUnicast() {
		return a.Unmap(), nil
	}
	return netip.Addr{}, nil
}

func (p *Provider) EgressAddr(ctx context.Context) (netip.Addr, error) {
	c, e := p.config(ctx)
	return p.serverAddr(ctx, c, e)
}

func (p *Provider) Reach(ctx context.Context) error {
	c, e := p.config(ctx)
	if c.Self == "" {
		return nil
	}
	_, err := p.serverAddr(ctx, c, e)
	return err
}

// serverAddr is the server's address on c.Network: its own when it runs in a container, else the bridge's.
func (p *Provider) serverAddr(ctx context.Context, c Config, e *engine) (netip.Addr, error) {
	if c.Self != "" {
		a, err := p.selfAddr(ctx, c, e)
		if err != nil || a.IsValid() {
			return a, err
		}
		// It fails too when another call joined meanwhile, so the address decides.
		_ = p.joinSelf(ctx, c, e)
		if a, err = p.selfAddr(ctx, c, e); err == nil && !a.IsValid() {
			err = devices.ErrUnavailable
		}
		return a, err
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
