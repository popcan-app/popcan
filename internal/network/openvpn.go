package network

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/routing"
	"github.com/popcan-app/popcan/internal/secrets"
	"github.com/popcan-app/popcan/internal/store/db"
)

var (
	ErrLogin   = errors.New("network: the VPN needs a username and password")
	ErrSecrets = errors.New("network: Stash is unavailable")
)

const loginReader = "Internet: VPN"

type openvpnConfig struct {
	routing.OpenVPN
	Username string `json:"username,omitempty"`
	Secret   string `json:"secret,omitempty"`
}

type ExitChange struct {
	Name     *string
	Enabled  *bool
	Config   *string
	Username *string
	Password *string
	Country  *string
	Tags     *[]string
}

func (s *Service) SetSecrets(sec secrets.Store) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sec = sec
}

type ExitValidator interface {
	Validate(specs []exits.Spec) error
}

func (s *Service) SetExitValidator(v ExitValidator) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.check = v
}

func (s *Service) validExit(sp exits.Spec) bool {
	s.mu.Lock()
	v := s.check
	s.mu.Unlock()
	return v == nil || v.Validate([]exits.Spec{sp}) == nil
}

func (s *Service) secrets() secrets.Store {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sec
}

func readOpenVPN(r db.VpnExit) openvpnConfig {
	var c openvpnConfig
	_ = json.Unmarshal([]byte(r.Config), &c)
	return c
}

func loginFrom(o routing.OpenVPN, user, pass *string) (string, string, bool) {
	u, p := o.InlineUsername, o.InlinePassword
	if user != nil && *user != "" {
		u = *user
	}
	if pass != nil && *pass != "" {
		p = *pass
	}
	if u == "" && p == "" {
		return "", "", false
	}
	return u, p, true
}

func (s *Service) putLogin(ctx context.Context, id, name, user, pass string) (string, error) {
	sec := s.secrets()
	if sec == nil {
		return "", ErrSecrets
	}
	got, err := sec.Put(ctx, id, secrets.Secret{Kind: secrets.KindPassword, Name: "VPN: " + name, Username: user, Value: pass, Private: true})
	if errors.Is(err, secrets.ErrNotFound) && id != "" {
		return s.putLogin(ctx, "", name, user, pass)
	}
	if err != nil {
		return "", ErrSecrets
	}
	return got, nil
}

func (s *Service) dropLogin(ctx context.Context, id string) {
	if sec := s.secrets(); sec != nil && id != "" {
		_ = sec.Delete(ctx, id)
	}
}

func (s *Service) ImportOpenVPN(ctx context.Context, name, profile, user, pass string) (Exit, error) {
	name, err := checkName(name)
	if err != nil {
		return Exit{}, err
	}
	o, err := routing.ParseOpenVPN(profile)
	if err != nil {
		return Exit{}, err
	}
	var rb [6]byte
	_, _ = rand.Read(rb[:])
	id := "ov-" + hex.EncodeToString(rb[:])
	if !s.validExit(exits.Spec{ID: id, Kind: exits.KindOpenVPN, OpenVPN: o}) {
		return Exit{}, routing.ErrOpenVPN
	}
	s.np.exitsMu.Lock()
	defer s.np.exitsMu.Unlock()
	if err := s.oneMoreExit(ctx); err != nil {
		return Exit{}, err
	}
	c := openvpnConfig{OpenVPN: o}
	if o.AuthUserPass {
		u, p, ok := loginFrom(o, &user, &pass)
		if !ok || !routing.ValidLogin(u, p) {
			return Exit{}, ErrLogin
		}
		if c.Secret, err = s.putLogin(ctx, "", name, u, p); err != nil {
			return Exit{}, err
		}
		c.Username = u
	}
	b, _ := json.Marshal(c)
	row := db.VpnExit{ID: id, Name: name, Kind: exits.KindOpenVPN, Config: string(b), Enabled: 1, CreatedAt: s.now().Unix(), Tags: "[]"}
	if err := s.q.PutVPNExit(ctx, db.PutVPNExitParams(row)); err != nil {
		s.dropLogin(ctx, c.Secret)
		return Exit{}, err
	}
	s.changed()
	return toExit(row), nil
}

func (s *Service) changeOpenVPN(ctx context.Context, r *db.VpnExit, ch ExitChange) (func(), error) {
	c := readOpenVPN(*r)
	if ch.Config != nil {
		o, err := routing.ParseOpenVPN(*ch.Config)
		if err != nil {
			return nil, err
		}
		if !s.validExit(exits.Spec{ID: r.ID, Kind: exits.KindOpenVPN, OpenVPN: o}) {
			return nil, routing.ErrOpenVPN
		}
		c.OpenVPN = o
	}
	var cleanup func()
	u, p, given := loginFrom(c.OpenVPN, ch.Username, ch.Password)
	switch {
	case !c.AuthUserPass:
		if old := c.Secret; old != "" {
			cleanup = func() { s.dropLogin(ctx, old) }
		}
		c.Username, c.Secret = "", ""
	case given:
		if u == "" {
			u = c.Username
		}
		if p == "" && c.Secret == "" {
			return nil, ErrLogin
		}
		check := p
		if check == "" {
			check = "kept"
		}
		if !routing.ValidLogin(u, check) {
			return nil, ErrLogin
		}
		id, err := s.putLogin(ctx, c.Secret, r.Name, u, p)
		if err != nil {
			return nil, err
		}
		c.Secret, c.Username = id, u
	case c.Secret == "" || c.Username == "":
		return nil, ErrLogin
	}
	b, _ := json.Marshal(c)
	r.Config = string(b)
	return cleanup, nil
}

func (s *Service) openvpnSpec(ctx context.Context, r db.VpnExit) exits.Spec {
	c := readOpenVPN(r)
	sp := exits.Spec{ID: r.ID, Kind: r.Kind, OpenVPN: c.OpenVPN}
	if c.AuthUserPass && c.Secret != "" {
		if sec := s.secrets(); sec != nil {
			if pw, err := sec.Value(ctx, c.Secret, loginReader); err == nil {
				sp.Login = exits.Login{Username: c.Username, Password: pw}
			}
		}
	}
	return sp
}

func openvpnExit(e *Exit, r db.VpnExit) {
	c := readOpenVPN(r)
	if len(c.Remotes) > 0 {
		e.Endpoint = hostPort(c.Remotes[0].Host, c.Remotes[0].Port)
	}
	e.DNS = c.DNS
	e.Login = c.AuthUserPass
	e.Username = c.Username
}

func hostPort(host string, port int) string {
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return host + ":" + strconv.Itoa(port)
}

func openvpnConfigText(r db.VpnExit) string {
	c := readOpenVPN(r)
	var b strings.Builder
	b.WriteString("client\ndev tun\n")
	for _, rm := range c.Remotes {
		b.WriteString("remote " + rm.Host + " " + strconv.Itoa(rm.Port) + " " + rm.Proto + "\n")
	}
	if c.RemoteCertTLS {
		b.WriteString("remote-cert-tls server\n")
	}
	if c.VerifyX509Name != "" {
		b.WriteString("verify-x509-name \"" + c.VerifyX509Name + "\" " + c.VerifyX509Type + "\n")
	}
	for _, kv := range [][2]string{{"cipher", c.Cipher}, {"data-ciphers", strings.Join(c.DataCiphers, ":")}, {"auth", c.Auth}, {"tls-version-min", c.TLSVersionMin}} {
		if kv[1] != "" {
			b.WriteString(kv[0] + " " + kv[1] + "\n")
		}
	}
	if c.Compress != "" {
		b.WriteString(c.Compress + "\n")
	}
	for _, d := range c.DNS {
		b.WriteString("dhcp-option DNS " + d + "\n")
	}
	if c.AuthUserPass {
		b.WriteString("auth-user-pass\n# username " + c.Username + ", password in Stash\n")
	}
	b.WriteString("<ca>\n" + c.CA + "</ca>\n")
	if c.Cert != "" {
		b.WriteString("<cert>\n" + c.Cert + "</cert>\n<key>\n(hidden)\n</key>\n")
	}
	for _, kv := range [][2]string{{"tls-auth", c.TLSAuth}, {"tls-crypt", c.TLSCrypt}, {"tls-crypt-v2", c.TLSCryptV2}} {
		if kv[1] != "" {
			b.WriteString("<" + kv[0] + ">\n(hidden)\n</" + kv[0] + ">\n")
		}
	}
	return b.String()
}
