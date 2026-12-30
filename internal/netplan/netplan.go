package netplan

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/dialguard"
	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/traffic"
)

const (
	Version = 1

	RouteID      = "popcan"
	PortTCP      = 7310
	PortDNS      = 7311
	PortMitm     = 7312
	PortRouteDNS = 7313
	PortEgress   = 7320

	MaxConfig    = 1 << 20
	MaxUIDs      = 4096
	MaxPackages  = 64
	MaxAppExits  = 1024
	MaxWindows   = 64
	MaxPins      = 512
	MaxUpstreams = 8
	MaxPEM       = 16 << 10
	MaxBlocklist = 32 << 20
	MaxGuard     = 64
	deviceBits6  = 16
	MaxLAN       = 32
	MaxLocation  = 64
	MaxWindow    = 30 * time.Minute

	HeaderExit   = "Popcan-Exit"
	HeaderReason = "Popcan-Reason"

	ReasonToken      = "token"
	ReasonExit       = "exit-unknown"
	ReasonDown       = "exit-down"
	ReasonDial       = "dial-failed"
	ReasonBusy       = "busy"
	ReasonBadRequest = "bad-request"
)

var ErrConfig = errors.New("netplan: invalid sidecar config")

var Blocklists = []string{"ads", "malware", "adult"}

type Sidecar struct {
	Version    int            `json:"version"`
	Generation uint64         `json:"generation"`
	Location   string         `json:"location"`
	Listeners  Listeners      `json:"listeners"`
	Egress     Egress         `json:"egress"`
	KillSwitch bool           `json:"killSwitch"`
	UIDs       []UID          `json:"uids"`
	Rules      routing.Rules  `json:"rules"`
	Apps       []AppExit      `json:"apps"`
	Exits      []string       `json:"exits"`
	Guard      []netip.Prefix `json:"guard"`
	DNS        DNS            `json:"dns"`
	Mitm       Mitm           `json:"mitm"`
}

type Listeners struct {
	TCP      int `json:"tcp"`
	DNS      int `json:"dns"`
	RouteDNS int `json:"routeDns"`
	Mitm     int `json:"mitm"`
}

type Egress struct {
	Addr  string `json:"addr"`
	Token string `json:"token"`
}

type UID struct {
	UID      int      `json:"uid"`
	Packages []string `json:"packages"`
}

type AppExit struct {
	Package string `json:"package"`
	Exit    string `json:"exit"`
	Strict  bool   `json:"strict,omitempty"`
}

type Upstream struct {
	Protocol   string `json:"protocol"`
	Addr       string `json:"addr,omitempty"`
	ServerName string `json:"serverName,omitempty"`
	URL        string `json:"url,omitempty"`
}

type BlocklistRef struct {
	ID     string `json:"id"`
	SHA256 string `json:"sha256"`
}

type ExitDNS struct {
	Exit    string   `json:"exit"`
	Servers []string `json:"servers"`
}

type DNS struct {
	Upstreams  []Upstream     `json:"upstreams"`
	Fallback   []Upstream     `json:"fallback"`
	Blocklists []BlocklistRef `json:"blocklists"`
	Allow      []string       `json:"allow"`
	VPNDNS     bool           `json:"vpnDns"`
	ExitDNS    []ExitDNS      `json:"exitDns"`
}

type Window struct {
	Package string    `json:"package"`
	Until   time.Time `json:"until"`
}

type Pin struct {
	Package string `json:"package"`
	Host    string `json:"host"`
	Reason  string `json:"reason,omitempty"`
}

type Decrypt struct {
	Package string       `json:"package"`
	Mode    traffic.Mode `json:"mode"`
}

type Mitm struct {
	CertPEM []byte       `json:"certPem,omitempty"`
	KeyPEM  []byte       `json:"keyPem,omitempty"`
	Default traffic.Mode `json:"default,omitempty"`
	Never   []string     `json:"never,omitempty"`
	Apps    []Decrypt    `json:"apps"`
	Windows []Window     `json:"windows"`
	Pins    []Pin        `json:"pins"`
}

var (
	locationRe = regexp.MustCompile(`^(UTC|Local|[A-Za-z]+(/[A-Za-z0-9_+-]+){1,2})$`)
	tokenRe    = regexp.MustCompile(`^[A-Za-z0-9_-]{32,128}$`)
	hexRe      = regexp.MustCompile(`^[0-9a-f]{64}$`)
	hostRe     = regexp.MustCompile(`^([a-z0-9-]+\.)*[a-z0-9-]+$`)
)

func validAppTarget(s string) bool {
	_, _, ok := deviceapi.ParseAppTarget(s)
	return ok
}

func (s Sidecar) String() string {
	return fmt.Sprintf("netplan.Sidecar{generation:%d}", s.Generation)
}

func (s Sidecar) GoString() string { return s.String() }

func (s Sidecar) LogValue() slog.Value {
	return slog.GroupValue(slog.Uint64("generation", s.Generation))
}

func (s *Sidecar) Guarded(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() || a.IsLoopback() || a.IsUnspecified() || a.IsMulticast() || a.IsLinkLocalUnicast() ||
		a.IsInterfaceLocalMulticast() || a.IsLinkLocalMulticast() {
		return true
	}
	if ap, err := netip.ParseAddrPort(s.Egress.Addr); err == nil && ap.Addr().Unmap() == a {
		return true
	}
	return dialguard.Within(s.Guard, a)
}

func (s *Sidecar) Prints() (policy, uids string) {
	return digest(struct {
		KillSwitch bool
		Rules      routing.Rules
		Apps       []AppExit
		Exits      []string
	}{s.KillSwitch, s.Rules, s.Apps, s.Exits}), digest(s.UIDs)
}

func digest[T any](v T) string {
	b, _ := json.Marshal(v)
	var again T
	if json.Unmarshal(b, &again) == nil {
		b, _ = json.Marshal(again)
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func IsolationPorts(apiPort int) []int {
	ports := []int{PortTCP, PortDNS, PortMitm, PortRouteDNS}
	if apiPort > 0 && apiPort <= 65535 && !slices.Contains(ports, apiPort) {
		ports = append(ports, apiPort)
	}
	slices.Sort(ports)
	return ports
}

func Decode(b []byte) (Sidecar, error) {
	var s Sidecar
	if len(b) == 0 || len(b) > MaxConfig {
		return s, ErrConfig
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&s) != nil || d.More() {
		return Sidecar{}, ErrConfig
	}
	if err := s.Validate(); err != nil {
		return Sidecar{}, err
	}
	return s, nil
}

func Encode(s Sidecar) ([]byte, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	b, err := json.Marshal(s)
	if err != nil || len(b) > MaxConfig {
		return nil, ErrConfig
	}
	return b, nil
}

func port(p int) bool { return p > 0 && p <= 65535 }

func validEgress(e Egress) bool {
	ap, err := netip.ParseAddrPort(e.Addr)
	if err != nil || ap.Port() == 0 || !tokenRe.MatchString(e.Token) {
		return false
	}
	return ap.Addr().Unmap().IsGlobalUnicast()
}

func validLocation(l string) bool {
	if len(l) > MaxLocation || !locationRe.MatchString(l) || l == "Local" {
		return false
	}
	_, err := time.LoadLocation(l)
	return err == nil
}

func (l Listeners) valid() bool {
	ports := []int{l.TCP, l.DNS, l.RouteDNS, l.Mitm}
	for _, p := range ports {
		if !port(p) {
			return false
		}
	}
	slices.Sort(ports)
	return len(slices.Compact(ports)) == 4
}

func validUpstream(u Upstream) bool {
	switch u.Protocol {
	case "system":
		return u.Addr == "" && u.URL == "" && u.ServerName == ""
	case "plain":
		_, err := netip.ParseAddr(u.Addr)
		return err == nil && u.URL == "" && u.ServerName == ""
	case "dot":
		_, err := netip.ParseAddr(u.Addr)
		return err == nil && u.URL == "" && len(u.ServerName) <= 253 && hostRe.MatchString(u.ServerName)
	case "doh":
		return u.Addr == "" && u.ServerName == "" && len(u.URL) <= 255 && strings.HasPrefix(u.URL, "https://") && !strings.ContainsAny(u.URL, "@ \t\r\n")
	}
	return false
}

func (s *Sidecar) Validate() error {
	if s.Version != Version || s.Generation == 0 || !validLocation(s.Location) ||
		!s.Listeners.valid() || !validEgress(s.Egress) || len(s.UIDs) > MaxUIDs || len(s.Apps) > MaxAppExits ||
		len(s.Exits) > exits.MaxExits || len(s.Guard) > MaxGuard {
		return ErrConfig
	}
	for _, p := range s.Guard {
		if !p.IsValid() || p != p.Masked() {
			return ErrConfig
		}
	}
	known := map[string]bool{}
	for _, e := range s.Exits {
		if !exits.ValidID(e) || known[e] {
			return ErrConfig
		}
		known[e] = true
	}
	if _, err := routing.Check(s.Rules, known); err != nil {
		return ErrConfig
	}
	uids := map[int]bool{}
	pkgs := map[string]bool{}
	for _, u := range s.UIDs {
		user, app := u.UID/100000, u.UID%100000
		if u.UID < 0 || !deviceapi.ValidProfileUser(user) || app < 10000 || app > 29999 || uids[u.UID] || len(u.Packages) == 0 || len(u.Packages) > MaxPackages {
			return ErrConfig
		}
		uids[u.UID] = true
		for _, p := range u.Packages {
			target := deviceapi.FormatAppTarget(p, user)
			if !deviceapi.ValidPackage(p) || pkgs[target] {
				return ErrConfig
			}
			pkgs[target] = true
		}
	}
	apps := map[string]bool{}
	for _, a := range s.Apps {
		if !validAppTarget(a.Package) || apps[a.Package] ||
			(a.Exit != routing.ExitDirect && a.Exit != routing.ExitBlock && !exits.ValidID(a.Exit)) {
			return ErrConfig
		}
		apps[a.Package] = true
	}
	if err := s.DNS.validate(known); err != nil {
		return err
	}
	return s.Mitm.validate()
}

func (d *DNS) validate(known map[string]bool) error {
	if len(d.Upstreams) == 0 || len(d.Upstreams) > MaxUpstreams || len(d.Fallback) > MaxUpstreams ||
		len(d.Blocklists) > len(Blocklists) || len(d.Allow) > 500 || len(d.ExitDNS) > exits.MaxExits {
		return ErrConfig
	}
	for _, u := range append(slices.Clone(d.Upstreams), d.Fallback...) {
		if !validUpstream(u) {
			return ErrConfig
		}
	}
	seen := map[string]bool{}
	for _, b := range d.Blocklists {
		if !slices.Contains(Blocklists, b.ID) || seen[b.ID] || !hexRe.MatchString(b.SHA256) {
			return ErrConfig
		}
		seen[b.ID] = true
	}
	for _, a := range d.Allow {
		if len(a) > 253 || !hostRe.MatchString(strings.TrimPrefix(a, "*.")) {
			return ErrConfig
		}
	}
	for _, e := range d.ExitDNS {
		if !known[e.Exit] || len(e.Servers) == 0 || len(e.Servers) > 4 {
			return ErrConfig
		}
		for _, sv := range e.Servers {
			if _, err := netip.ParseAddr(sv); err != nil {
				return ErrConfig
			}
		}
	}
	return nil
}

func validCA(certPEM, keyPEM []byte) bool {
	if len(certPEM) == 0 || len(certPEM) > MaxPEM || len(keyPEM) == 0 || len(keyPEM) > MaxPEM {
		return false
	}
	if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
		return false
	}
	b, _ := pem.Decode(certPEM)
	if b == nil {
		return false
	}
	c, err := x509.ParseCertificate(b.Bytes)
	return err == nil && c.IsCA
}

func (m *Mitm) validate() error {
	if len(m.Apps) > MaxAppExits || len(m.Never) > MaxAppExits || len(m.Windows) > MaxWindows || len(m.Pins) > MaxPins {
		return ErrConfig
	}
	if (m.Default != "" && m.Default != traffic.Always) || (m.Default == "" && len(m.Never) > 0) {
		return ErrConfig
	}
	if len(m.Apps) > 0 || len(m.Windows) > 0 || m.Default != "" {
		if !validCA(m.CertPEM, m.KeyPEM) {
			return ErrConfig
		}
	} else if len(m.CertPEM) > 0 || len(m.KeyPEM) > 0 {
		return ErrConfig
	}
	seen := map[string]bool{}
	for _, a := range m.Apps {
		if !validAppTarget(a.Package) || seen[a.Package] || (a.Mode != traffic.Always && a.Mode != traffic.Task) {
			return ErrConfig
		}
		seen[a.Package] = true
	}
	clear(seen)
	for _, pkg := range m.Never {
		if !validAppTarget(pkg) || seen[pkg] {
			return ErrConfig
		}
		seen[pkg] = true
	}
	clear(seen)
	for _, w := range m.Windows {
		if !validAppTarget(w.Package) || seen[w.Package] || w.Until.IsZero() {
			return ErrConfig
		}
		seen[w.Package] = true
	}
	clear(seen)
	for _, p := range m.Pins {
		k := p.Package + " " + p.Host
		if !validAppTarget(p.Package) || p.Host == "" || traffic.PinHost(p.Host, "") != p.Host || seen[k] ||
			(p.Reason != "" && p.Reason != traffic.ReasonUpstream) {
			return ErrConfig
		}
		seen[k] = true
	}
	return nil
}
