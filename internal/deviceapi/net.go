package deviceapi

import (
	"context"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

type Route struct {
	ID    string `json:"id"`
	TCP   int    `json:"tcp"`
	UDP   int    `json:"udp,omitempty"`
	DNS   int    `json:"dns,omitempty"`
	Proxy string `json:"proxy,omitempty"`
}

type Mitm struct {
	TCP   int    `json:"tcp"`
	Ports []int  `json:"ports,omitempty"`
	QUIC  string `json:"quic,omitempty"`
}

type NetDNS struct {
	Port int  `json:"port"`
	All  bool `json:"all"`
}

type NetApp struct {
	Package    string   `json:"package,omitempty"`
	UID        int      `json:"uid,omitempty"`
	Packages   []string `json:"packages,omitempty"`
	Route      string   `json:"route,omitempty"`
	Mitm       bool     `json:"mitm"`
	Decrypt    string   `json:"decrypt,omitempty"`
	Decrypting bool     `json:"decrypting"`
	DNS        bool     `json:"dns"`
}

type NetDefault struct {
	Route string `json:"route"`
	Mitm  bool   `json:"mitm"`
}

type NetState struct {
	Routes  []Route    `json:"routes"`
	Mitm    *Mitm      `json:"mitm"`
	Default NetDefault `json:"default"`
	NewApps string     `json:"newApps,omitempty"`
	DNS     *NetDNS    `json:"dns"`
	Apps    []NetApp   `json:"apps"`
}

const (
	NewAppsDefault = "default"
	NewAppsReject  = "reject"
)

type NetAppChoice struct {
	Package string  `json:"package"`
	UID     int     `json:"uid,omitempty"`
	Route   *string `json:"route,omitempty"`
	Mitm    *bool   `json:"mitm,omitempty"`
	Decrypt *string `json:"decrypt,omitempty"`
	DNS     *bool   `json:"dns,omitempty"`
	Remove  bool    `json:"-"`
}

type NetOwner struct {
	UID        int      `json:"uid"`
	Packages   []string `json:"packages"`
	Mitm       bool     `json:"mitm"`
	Decrypting bool     `json:"decrypting"`
	DNS        bool     `json:"dns"`
}

type CACert struct {
	SHA256 string `json:"sha256"`
	Source string `json:"source"`
}

const (
	MaxNetApps    = 500
	MaxNetChoices = 4096
)

var (
	packageName  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)+$`)
	storable     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z][A-Za-z0-9_]*)+$`)
	sharedUserID = regexp.MustCompile(`^[A-Za-z0-9_.]+$`)
	routeID      = regexp.MustCompile(`^[a-z0-9-]{1,32}$`)
)

func ValidPackage(p string) bool { return len(p) <= 255 && packageName.MatchString(p) }

func ParseAppTarget(s string) (pkg string, user int, ok bool) {
	p, rest, hasAt := strings.Cut(s, "@")
	if !ValidPackage(p) {
		return "", 0, false
	}
	if !hasAt {
		return p, 0, true
	}
	if rest == "" || (len(rest) > 1 && rest[0] == '0') {
		return "", 0, false
	}
	u, err := strconv.Atoi(rest)
	if err != nil || !ValidProfileUser(u) || u == 0 {
		return "", 0, false
	}
	return p, u, true
}

func FormatAppTarget(pkg string, user int) string {
	if user <= 0 {
		return pkg
	}
	return pkg + "@" + strconv.Itoa(user)
}

func StorablePackage(p string) bool { return len(p) <= 255 && storable.MatchString(p) }

func (c *Client) NetState(ctx context.Context) (NetState, error) {
	var out NetState
	err := c.Call(ctx, "net.state", nil, &out)
	return out, err
}

func (c *Client) NetRoutesSet(ctx context.Context, routes []Route, mitm *Mitm) (NetState, error) {
	if len(routes) > 16 || (mitm != nil && (mitm.TCP < 1 || mitm.TCP > 65535)) {
		return NetState{}, ErrInvalid
	}
	if routes == nil {
		routes = []Route{}
	}
	var out NetState
	err := c.Call(ctx, "net.routes.set", map[string]any{"routes": routes, "mitm": mitm}, &out)
	return out, err
}

func (c *Client) NetAppsSet(ctx context.Context, apps []NetAppChoice) (NetState, error) {
	if len(apps) > MaxNetApps {
		return NetState{}, ErrInvalid
	}
	items := make([]any, 0, len(apps))
	for _, a := range apps {
		if !ValidPackage(a.Package) || a.UID < 0 || (a.Decrypt != nil && *a.Decrypt != "always" && *a.Decrypt != "window") ||
			(a.Route != nil && !routeID.MatchString(*a.Route)) ||
			(a.Remove && (a.Route != nil || a.Mitm != nil || a.Decrypt != nil || a.DNS != nil)) {
			return NetState{}, ErrInvalid
		}
		if !a.Remove {
			items = append(items, a)
			continue
		}
		item := map[string]any{"package": a.Package, "route": nil, "mitm": nil}
		if a.UID > 0 {
			item["uid"] = a.UID
		}
		if c.hello.Has("mitmWindows") {
			item["decrypt"], item["mitmUntil"] = nil, nil
		}
		if c.hello.Has("dnsSteering") {
			item["dns"] = nil
		}
		items = append(items, item)
	}
	var out NetState
	err := c.Call(ctx, "net.apps.set", map[string]any{"apps": items}, &out)
	return out, err
}

func (c *Client) NetAppsClear(ctx context.Context) (NetState, error) {
	var out NetState
	err := c.Call(ctx, "net.apps.clear", nil, &out)
	return out, err
}

func (c *Client) NetDNSSet(ctx context.Context, port int, all bool) (NetState, error) {
	if port < 0 || port > 65535 {
		return NetState{}, ErrInvalid
	}
	var p any
	if port > 0 {
		p = port
	}
	var out NetState
	err := c.Call(ctx, "net.dns.set", map[string]any{"port": p, "all": all}, &out)
	return out, err
}

func (c *Client) NetMitmWindow(ctx context.Context, packages []string, durationMs int64) error {
	if len(packages) == 0 || len(packages) > 64 || durationMs < 0 || durationMs > 30*60*1000 {
		return ErrInvalid
	}
	for _, p := range packages {
		if !ValidPackage(p) {
			return ErrInvalid
		}
	}
	return c.Call(ctx, "net.mitm.window", map[string]any{"packages": packages, "durationMs": durationMs}, nil)
}

func (c *Client) NetOwner(ctx context.Context, src, dst netip.AddrPort) (NetOwner, error) {
	if !src.IsValid() || !dst.IsValid() {
		return NetOwner{}, ErrInvalid
	}
	var out NetOwner
	err := c.Call(ctx, "net.owner", map[string]any{"proto": "tcp", "src": src.Addr().String(), "srcPort": src.Port(), "dst": dst.Addr().String(), "dstPort": dst.Port()}, &out)
	if len(out.Packages) > 64 {
		out.Packages = out.Packages[:64]
	}
	return out, err
}

func (c *Client) CAList(ctx context.Context) ([]CACert, error) {
	var out struct {
		Certificates []CACert `json:"certificates"`
	}
	err := c.Call(ctx, "ca.list", nil, &out)
	if len(out.Certificates) > 256 {
		out.Certificates = out.Certificates[:256]
	}
	return out.Certificates, err
}

func (c *Client) CAAdd(ctx context.Context, pem []byte) (CACert, error) {
	if len(pem) == 0 || len(pem) > 16<<10 {
		return CACert{}, ErrInvalid
	}
	var out CACert
	err := c.Call(ctx, "ca.add", map[string]string{"pem": string(pem)}, &out)
	return out, err
}
