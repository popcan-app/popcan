package routing

import (
	"errors"
	"net/netip"
	"net/url"
	"strings"
)

var ErrDNS = errors.New("routing: invalid DNS settings")

type Resolver struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Servers []string `json:"servers"`
	DoH     string   `json:"doh,omitempty"`
	DoT     string   `json:"dot,omitempty"`
	Tags    []string `json:"tags"`
}

var Resolvers = []Resolver{
	{ID: "default", Name: "Server default", Servers: []string{}, Tags: []string{}},
	{ID: "cloudflare", Name: "Cloudflare", Servers: []string{"1.1.1.1", "1.0.0.1"}, DoH: "https://cloudflare-dns.com/dns-query", DoT: "one.one.one.one", Tags: []string{"fast", "no-logs"}},
	{ID: "google", Name: "Google Public DNS", Servers: []string{"8.8.8.8", "8.8.4.4"}, DoH: "https://dns.google/dns-query", DoT: "dns.google", Tags: []string{"fast"}},
	{ID: "quad9", Name: "Quad9", Servers: []string{"9.9.9.9", "149.112.112.112"}, DoH: "https://dns.quad9.net/dns-query", DoT: "dns.quad9.net", Tags: []string{"malware"}},
	{ID: "adguard", Name: "AdGuard DNS", Servers: []string{"94.140.14.14", "94.140.15.15"}, DoH: "https://dns.adguard-dns.com/dns-query", DoT: "dns.adguard-dns.com", Tags: []string{"ads", "trackers"}},
	{ID: "mullvad", Name: "Mullvad DNS", Servers: []string{"194.242.2.3"}, DoH: "https://adblock.dns.mullvad.net/dns-query", DoT: "adblock.dns.mullvad.net", Tags: []string{"ads", "no-logs"}},
	{ID: "custom", Name: "Custom", Servers: []string{}, Tags: []string{}},
}

type DNS struct {
	Resolver string            `json:"resolver" maxLength:"32"`
	Custom   []string          `json:"custom" maxItems:"4"`
	Protocol string            `json:"protocol" enum:"plain,doh,dot"`
	Fallback bool              `json:"fallback"`
	Blocks   DNSBlocks         `json:"blocks"`
	Allow    []string          `json:"allow" maxItems:"500"`
	Devices  map[string]string `json:"devices"`
}

type DNSBlocks struct {
	Ads     bool `json:"ads"`
	Malware bool `json:"malware"`
	Adult   bool `json:"adult"`
}

func DefaultDNS() DNS {
	return DNS{Resolver: "default", Custom: []string{}, Protocol: "plain", Blocks: DNSBlocks{Ads: true, Malware: true}, Allow: []string{}, Devices: map[string]string{}}
}

func resolver(id string) bool {
	for _, r := range Resolvers {
		if r.ID == id {
			return true
		}
	}
	return false
}

func customServer(s string) bool {
	if _, err := netip.ParseAddr(s); err == nil {
		return true
	}
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && len(s) <= 255
}

func (d *DNS) Check() error {
	if !resolver(d.Resolver) || (d.Protocol != "plain" && d.Protocol != "doh" && d.Protocol != "dot") || len(d.Custom) > 4 || len(d.Allow) > 500 || len(d.Devices) > 256 {
		return ErrDNS
	}
	if d.Resolver == "custom" && len(d.Custom) == 0 {
		return ErrDNS
	}
	for _, s := range d.Custom {
		if !customServer(s) {
			return ErrDNS
		}
	}
	for i, a := range d.Allow {
		a = strings.ToLower(strings.TrimSpace(a))
		if !domainRe.MatchString(a) {
			return ErrDNS
		}
		d.Allow[i] = a
	}
	for dev, r := range d.Devices {
		if dev == "" || len(dev) > 64 || !resolver(r) || r == "custom" {
			return ErrDNS
		}
	}
	if d.Custom == nil {
		d.Custom = []string{}
	}
	if d.Allow == nil {
		d.Allow = []string{}
	}
	if d.Devices == nil {
		d.Devices = map[string]string{}
	}
	return nil
}

type Safety struct {
	KillSwitch bool     `json:"killSwitch"`
	VPNDNS     bool     `json:"vpnDns"`
	Reconnect  int      `json:"reconnect" minimum:"0" maximum:"300"`
	LAN        string   `json:"lan,omitempty" enum:"auto,off,custom" doc:"Which of the server's networks apps may not reach: auto (detected, the default when left out), off or custom"`
	LANSubnets []string `json:"lanSubnets,omitempty" maxItems:"16" doc:"The subnets for lan custom"`
}

func DefaultSafety() Safety { return Safety{KillSwitch: true, VPNDNS: true, Reconnect: 10} }
