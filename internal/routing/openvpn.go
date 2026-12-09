package routing

import (
	"bufio"
	"bytes"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var (
	ErrOpenVPN            = errors.New("routing: invalid OpenVPN profile")
	ErrOpenVPNUnsupported = errors.New("routing: unsupported OpenVPN profile")
)

const (
	MaxOpenVPNProfile = 64 * 1024
	MaxOpenVPNLogin   = 256
	maxOVPNBlock      = 32 * 1024
	maxOVPNRemotes    = 16
	maxOVPNCerts      = 16
	maxOVPNTokens     = 16
	maxOVPNToken      = 512
	staticKeyBytes    = 256
	maxCryptV2Bytes   = 4096
)

type OpenVPNRemote struct {
	Host  string `json:"host"`
	Port  int    `json:"port"`
	Proto string `json:"proto"`
}

type OpenVPN struct {
	Remotes         []OpenVPNRemote `json:"remotes"`
	RemoteRandom    bool            `json:"remoteRandom,omitempty"`
	CA              string          `json:"ca"`
	Cert            string          `json:"cert,omitempty"`
	Key             string          `json:"key,omitempty"`
	ExtraCerts      string          `json:"extraCerts,omitempty"`
	TLSAuth         string          `json:"tlsAuth,omitempty"`
	TLSCrypt        string          `json:"tlsCrypt,omitempty"`
	TLSCryptV2      string          `json:"tlsCryptV2,omitempty"`
	KeyDirection    string          `json:"keyDirection,omitempty"`
	Cipher          string          `json:"cipher,omitempty"`
	DataCiphers     []string        `json:"dataCiphers,omitempty"`
	CipherFallback  string          `json:"cipherFallback,omitempty"`
	Auth            string          `json:"auth,omitempty"`
	TLSCipher       string          `json:"tlsCipher,omitempty"`
	TLSCipherSuites string          `json:"tlsCipherSuites,omitempty"`
	TLSVersionMin   string          `json:"tlsVersionMin,omitempty"`
	TLSVersionMax   string          `json:"tlsVersionMax,omitempty"`
	RemoteCertTLS   bool            `json:"remoteCertTls,omitempty"`
	VerifyX509Name  string          `json:"verifyX509Name,omitempty"`
	VerifyX509Type  string          `json:"verifyX509Type,omitempty"`
	Compress        string          `json:"compress,omitempty"`
	MTU             int             `json:"mtu,omitempty"`
	Ping            int             `json:"ping,omitempty"`
	PingRestart     int             `json:"pingRestart,omitempty"`
	AuthUserPass    bool            `json:"authUserPass,omitempty"`
	DNS             []string        `json:"dns,omitempty"`
	InlineUsername  string          `json:"-"`
	InlinePassword  string          `json:"-"`
}

var (
	ovpnNameRe   = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,64}$`)
	ovpnSuiteRe  = regexp.MustCompile(`^[A-Za-z0-9_.:+!@=-]{1,512}$`)
	ovpnTLSVerRe = regexp.MustCompile(`^1\.[0-3]$`)
)

var ovpnRefused = []string{
	"up", "down", "down-pre", "route-up", "route-pre-down", "ipchange", "tls-verify", "tls-export-cert",
	"auth-user-pass-verify", "client-connect", "client-disconnect", "learn-address", "plugin", "config", "cd",
	"chroot", "daemon", "inetd", "log", "log-append", "writepid", "status", "user", "group", "dev-node", "askpass",
	"http-proxy", "http-proxy-option", "socks-proxy", "pkcs12", "pkcs11-providers", "pkcs11-id", "cryptoapicert",
	"engine", "mode", "server", "server-bridge", "tls-server", "secret", "ifconfig", "static-challenge", "iproute",
	"management", "auth-gen-token", "client-config-dir", "tmp-dir", "lladdr", "providers", "peer-fingerprint",
}

var ovpnBlocks = []string{"ca", "cert", "extra-certs", "key", "tls-auth", "tls-crypt", "tls-crypt-v2", "auth-user-pass"}

var ovpnProtos = map[string]string{
	"udp": "udp", "udp4": "udp4", "udp6": "udp6",
	"tcp": "tcp", "tcp4": "tcp4", "tcp6": "tcp6",
	"tcp-client": "tcp", "tcp4-client": "tcp4", "tcp6-client": "tcp6",
}

type ovpnRemoteRaw struct {
	host        string
	port, proto string
}

func ParseOpenVPN(text string) (OpenVPN, error) {
	var o OpenVPN
	if len(text) > MaxOpenVPNProfile || strings.ContainsRune(text, 0) {
		return OpenVPN{}, ErrOpenVPN
	}
	p := &ovpnParser{o: &o, blocks: map[string]string{}, proto: "udp", port: "1194"}
	if err := p.run(text); err != nil {
		return OpenVPN{}, err
	}
	if err := p.finish(); err != nil {
		return OpenVPN{}, err
	}
	return o, nil
}

type ovpnParser struct {
	o       *OpenVPN
	blocks  map[string]string
	remotes []ovpnRemoteRaw
	proto   string
	port    string
}

func (p *ovpnParser) run(text string) error {
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 0, 4096), MaxOpenVPNProfile+1)
	block, body := "", strings.Builder{}
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if block != "" {
			if strings.EqualFold(line, "</"+block+">") {
				p.blocks[block] = body.String()
				block = ""
				body.Reset()
				continue
			}
			if body.Len()+len(line) > maxOVPNBlock {
				return ErrOpenVPN
			}
			body.WriteString(line)
			body.WriteByte('\n')
			continue
		}
		if line == "" || line[0] == '#' || line[0] == ';' {
			continue
		}
		if strings.HasPrefix(line, "<") && strings.HasSuffix(line, ">") {
			tag := strings.ToLower(line[1 : len(line)-1])
			if strings.HasPrefix(tag, "/") {
				return ErrOpenVPN
			}
			if !slices.Contains(ovpnBlocks, tag) {
				return ErrOpenVPNUnsupported
			}
			if _, dup := p.blocks[tag]; dup {
				return ErrOpenVPN
			}
			block = tag
			continue
		}
		toks, err := ovpnTokens(line)
		if err != nil {
			return err
		}
		if len(toks) == 0 {
			continue
		}
		if err := p.directive(strings.ToLower(strings.TrimPrefix(toks[0], "--")), toks[1:]); err != nil {
			return err
		}
	}
	if sc.Err() != nil || block != "" {
		return ErrOpenVPN
	}
	return nil
}

func ovpnTokens(line string) ([]string, error) {
	var out []string
	var cur strings.Builder
	in, quote, esc := false, byte(0), false
	flush := func() error {
		if in {
			if cur.Len() > maxOVPNToken || len(out) >= maxOVPNTokens {
				return ErrOpenVPN
			}
			out = append(out, cur.String())
		}
		cur.Reset()
		in = false
		return nil
	}
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case esc:
			cur.WriteByte(c)
			esc = false
		case quote == '\'':
			if c == '\'' {
				quote = 0
			} else {
				cur.WriteByte(c)
			}
		case c == '\\' && quote != '\'':
			esc, in = true, true
		case quote == '"':
			if c == '"' {
				quote = 0
			} else {
				cur.WriteByte(c)
			}
		case c == '"' || c == '\'':
			quote, in = c, true
		case c == ' ' || c == '\t':
			if err := flush(); err != nil {
				return nil, err
			}
		case (c == '#' || c == ';') && !in:
			return out, flush()
		default:
			cur.WriteByte(c)
			in = true
		}
		if c < 0x20 && c != '\t' {
			return nil, ErrOpenVPN
		}
	}
	if quote != 0 || esc {
		return nil, ErrOpenVPN
	}
	return out, flush()
}

func ovpnInt(s string, lo, hi int) (int, bool) {
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= lo && n <= hi
}

func inlineArg(args []string) error {
	if len(args) == 0 || args[0] == "[inline]" {
		return nil
	}
	return ErrOpenVPNUnsupported
}

func (p *ovpnParser) directive(d string, a []string) error {
	o := p.o
	if slices.Contains(ovpnRefused, d) || strings.HasPrefix(d, "management-") || strings.HasPrefix(d, "pkcs11-") {
		return ErrOpenVPNUnsupported
	}
	need := func(lo, hi int) error {
		if len(a) < lo || len(a) > hi {
			return ErrOpenVPN
		}
		return nil
	}
	name := func() (string, error) {
		if err := need(1, 1); err != nil {
			return "", err
		}
		if !ovpnNameRe.MatchString(a[0]) {
			return "", ErrOpenVPN
		}
		return a[0], nil
	}
	var err error
	switch d {
	case "dev":
		if err := need(1, 1); err != nil {
			return err
		}
		switch {
		case strings.HasPrefix(a[0], "tun"):
		case strings.HasPrefix(a[0], "tap"), a[0] == "null":
			return ErrOpenVPNUnsupported
		default:
			return ErrOpenVPN
		}
	case "dev-type":
		if err := need(1, 1); err != nil {
			return err
		}
		if a[0] != "tun" {
			return ErrOpenVPNUnsupported
		}
	case "proto":
		if err := need(1, 1); err != nil {
			return err
		}
		if _, ok := ovpnProtos[strings.ToLower(a[0])]; !ok {
			return ErrOpenVPNUnsupported
		}
		p.proto = strings.ToLower(a[0])
	case "port", "rport":
		if err := need(1, 1); err != nil {
			return err
		}
		if _, ok := ovpnInt(a[0], 1, 65535); !ok {
			return ErrOpenVPN
		}
		p.port = a[0]
	case "remote":
		if err := need(1, 3); err != nil {
			return err
		}
		if len(p.remotes) >= maxOVPNRemotes {
			return ErrOpenVPN
		}
		r := ovpnRemoteRaw{host: a[0]}
		if len(a) > 1 {
			r.port = a[1]
		}
		if len(a) > 2 {
			r.proto = strings.ToLower(a[2])
		}
		p.remotes = append(p.remotes, r)
	case "remote-random":
		o.RemoteRandom = true
	case "ca", "cert", "key", "extra-certs", "tls-crypt", "tls-crypt-v2":
		return inlineArg(a)
	case "tls-auth":
		if err := need(0, 2); err != nil {
			return err
		}
		if err := inlineArg(a); err != nil {
			return err
		}
		if len(a) == 2 {
			return p.keyDirection(a[1])
		}
	case "key-direction":
		if err := need(1, 1); err != nil {
			return err
		}
		return p.keyDirection(a[0])
	case "cipher":
		o.Cipher, err = name()
	case "data-ciphers-fallback":
		o.CipherFallback, err = name()
	case "auth":
		o.Auth, err = name()
	case "data-ciphers", "ncp-ciphers":
		if err := need(1, 1); err != nil {
			return err
		}
		list := strings.Split(a[0], ":")
		if len(list) > 16 {
			return ErrOpenVPN
		}
		for _, c := range list {
			if !ovpnNameRe.MatchString(c) || strings.Contains(c, ":") {
				return ErrOpenVPN
			}
		}
		o.DataCiphers = list
	case "tls-cipher", "tls-ciphersuites":
		if err := need(1, 1); err != nil {
			return err
		}
		if !ovpnSuiteRe.MatchString(a[0]) {
			return ErrOpenVPN
		}
		if d == "tls-cipher" {
			o.TLSCipher = a[0]
		} else {
			o.TLSCipherSuites = a[0]
		}
	case "tls-version-min", "tls-version-max":
		if err := need(1, 2); err != nil {
			return err
		}
		if !ovpnTLSVerRe.MatchString(a[0]) || (len(a) == 2 && a[1] != "or-highest") {
			return ErrOpenVPN
		}
		if d == "tls-version-min" {
			o.TLSVersionMin = a[0]
		} else {
			o.TLSVersionMax = a[0]
		}
	case "remote-cert-tls", "ns-cert-type":
		if err := need(1, 1); err != nil {
			return err
		}
		if a[0] != "server" {
			return ErrOpenVPN
		}
		o.RemoteCertTLS = true
	case "verify-x509-name":
		if err := need(1, 2); err != nil {
			return err
		}
		if !x509NameOK(a[0]) {
			return ErrOpenVPN
		}
		o.VerifyX509Name, o.VerifyX509Type = a[0], ""
		if len(a) == 2 {
			if !slices.Contains([]string{"subject", "name", "name-prefix"}, a[1]) {
				return ErrOpenVPN
			}
			o.VerifyX509Type = a[1]
		}
	case "comp-lzo":
		if err := need(0, 1); err != nil {
			return err
		}
		v := "yes"
		if len(a) == 1 {
			v = strings.ToLower(a[0])
		}
		if !slices.Contains([]string{"yes", "no", "adaptive"}, v) {
			return ErrOpenVPN
		}
		o.Compress = "comp-lzo " + v
	case "compress":
		if err := need(0, 1); err != nil {
			return err
		}
		v := "compress"
		if len(a) == 1 {
			if !slices.Contains([]string{"stub", "stub-v2", "lzo", "lz4", "lz4-v2"}, a[0]) {
				return ErrOpenVPN
			}
			v += " " + a[0]
		}
		o.Compress = v
	case "tun-mtu":
		if err := need(1, 1); err != nil {
			return err
		}
		n, ok := ovpnInt(a[0], 576, 9000)
		if !ok {
			return ErrOpenVPN
		}
		o.MTU = n
	case "ping", "ping-restart":
		if err := need(1, 1); err != nil {
			return err
		}
		n, ok := ovpnInt(a[0], 1, 3600)
		if !ok {
			return ErrOpenVPN
		}
		if d == "ping" {
			o.Ping = n
		} else {
			o.PingRestart = n
		}
	case "keepalive":
		if err := need(2, 2); err != nil {
			return err
		}
		x, ok1 := ovpnInt(a[0], 1, 3600)
		y, ok2 := ovpnInt(a[1], 1, 3600)
		if !ok1 || !ok2 {
			return ErrOpenVPN
		}
		o.Ping, o.PingRestart = x, y
	case "auth-user-pass":
		if err := need(0, 1); err != nil {
			return err
		}
		o.AuthUserPass = true
	case "dhcp-option":
		if err := need(1, 2); err != nil {
			return err
		}
		if k := strings.ToUpper(a[0]); (k == "DNS" || k == "DNS6") && len(a) == 2 {
			ip, err := netip.ParseAddr(a[1])
			if err != nil || ip.Zone() != "" || len(o.DNS) >= 8 {
				return ErrOpenVPN
			}
			o.DNS = append(o.DNS, ip.String())
		}
	}
	return err
}

func (p *ovpnParser) keyDirection(v string) error {
	if v != "0" && v != "1" {
		return ErrOpenVPN
	}
	p.o.KeyDirection = v
	return nil
}

func x509NameOK(s string) bool {
	if s == "" || len(s) > 256 {
		return false
	}
	for i := range len(s) {
		if c := s[i]; c < 0x20 || c > 0x7e || c == '"' || c == '\\' {
			return false
		}
	}
	return true
}

func validOVPNHost(h string) bool {
	if h == "" || len(h) > 253 {
		return false
	}
	if a, err := netip.ParseAddr(h); err == nil {
		return a.Zone() == "" && !a.IsUnspecified() && !a.IsMulticast()
	}
	if h[0] == '-' || h[0] == '.' {
		return false
	}
	for _, r := range h {
		if !(r == '.' || r == '-' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) { //nolint:staticcheck // reads as the allowed set
			return false
		}
	}
	return true
}

func (p *ovpnParser) finish() error {
	o := p.o
	if len(p.remotes) == 0 {
		return ErrOpenVPN
	}
	for _, r := range p.remotes {
		if !validOVPNHost(r.host) {
			return ErrOpenVPN
		}
		port, proto := r.port, r.proto
		if port == "" {
			port = p.port
		}
		if proto == "" {
			proto = p.proto
		}
		n, ok := ovpnInt(port, 1, 65535)
		if !ok {
			return ErrOpenVPN
		}
		pr, ok := ovpnProtos[proto]
		if !ok {
			return ErrOpenVPNUnsupported
		}
		o.Remotes = append(o.Remotes, OpenVPNRemote{Host: strings.ToLower(r.host), Port: n, Proto: pr})
	}
	var err error
	if o.CA, err = certs(p.blocks["ca"], true); err != nil {
		return err
	}
	if o.Cert, err = certs(p.blocks["cert"], false); err != nil {
		return err
	}
	if o.ExtraCerts, err = certs(p.blocks["extra-certs"], false); err != nil {
		return err
	}
	if o.Key, err = privateKey(p.blocks["key"]); err != nil {
		return err
	}
	if o.TLSAuth, err = staticKey(p.blocks["tls-auth"]); err != nil {
		return err
	}
	if o.TLSCrypt, err = staticKey(p.blocks["tls-crypt"]); err != nil {
		return err
	}
	if o.TLSCryptV2, err = cryptV2(p.blocks["tls-crypt-v2"]); err != nil {
		return err
	}
	if raw, ok := p.blocks["auth-user-pass"]; ok {
		lines := strings.Split(strings.TrimRight(raw, "\n"), "\n")
		if len(lines) != 2 || !ValidLogin(lines[0], lines[1]) {
			return ErrOpenVPN
		}
		o.InlineUsername, o.InlinePassword = lines[0], lines[1]
		o.AuthUserPass = true
	}
	if (o.Cert == "") != (o.Key == "") || (o.Cert == "" && !o.AuthUserPass) {
		return ErrOpenVPN
	}
	keys := 0
	for _, k := range []string{o.TLSAuth, o.TLSCrypt, o.TLSCryptV2} {
		if k != "" {
			keys++
		}
	}
	if keys > 1 {
		return ErrOpenVPN
	}
	return nil
}

func ValidLogin(user, pass string) bool {
	ok := func(s string) bool {
		return s != "" && len(s) <= MaxOpenVPNLogin && !strings.ContainsAny(s, "\x00\r\n")
	}
	return ok(user) && ok(pass)
}

func pemBlocks(raw string) ([]*pem.Block, error) {
	rest := []byte(raw)
	var out []*pem.Block
	for {
		b, r := pem.Decode(rest)
		if b == nil {
			if len(bytes.TrimSpace(rest)) != 0 {
				return nil, ErrOpenVPN
			}
			return out, nil
		}
		out = append(out, b)
		rest = r
	}
}

func certs(raw string, required bool) (string, error) {
	if strings.TrimSpace(raw) == "" {
		if required {
			return "", ErrOpenVPN
		}
		return "", nil
	}
	bs, err := pemBlocks(raw)
	if err != nil || len(bs) == 0 || len(bs) > maxOVPNCerts {
		return "", ErrOpenVPN
	}
	var out strings.Builder
	for _, b := range bs {
		if b.Type != "CERTIFICATE" || len(b.Headers) != 0 {
			return "", ErrOpenVPN
		}
		if _, err := x509.ParseCertificate(b.Bytes); err != nil {
			return "", ErrOpenVPN
		}
		out.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: b.Bytes}))
	}
	return out.String(), nil
}

func privateKey(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	bs, err := pemBlocks(raw)
	if err != nil || len(bs) != 1 {
		return "", ErrOpenVPN
	}
	b := bs[0]
	if b.Type == "ENCRYPTED PRIVATE KEY" || len(b.Headers) != 0 {
		return "", ErrOpenVPNUnsupported
	}
	switch b.Type {
	case "PRIVATE KEY":
		_, err = x509.ParsePKCS8PrivateKey(b.Bytes)
	case "RSA PRIVATE KEY":
		_, err = x509.ParsePKCS1PrivateKey(b.Bytes)
	case "EC PRIVATE KEY":
		_, err = x509.ParseECPrivateKey(b.Bytes)
	default:
		return "", ErrOpenVPN
	}
	if err != nil {
		return "", ErrOpenVPN
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: b.Type, Bytes: b.Bytes})), nil
}

const (
	staticBegin = "-----BEGIN OpenVPN Static key V1-----"
	staticEnd   = "-----END OpenVPN Static key V1-----"
	cryptV2Type = "OpenVPN tls-crypt-v2 client key"
)

func staticKey(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	var hexs strings.Builder
	state := 0
	for l := range strings.SplitSeq(raw, "\n") {
		l = strings.TrimSpace(l)
		switch {
		case l == "" || (state == 0 && l[0] == '#'):
		case state == 0 && l == staticBegin:
			state = 1
		case state == 1 && l == staticEnd:
			state = 2
		case state == 1:
			hexs.WriteString(l)
		default:
			return "", ErrOpenVPN
		}
	}
	b, err := hex.DecodeString(hexs.String())
	if state != 2 || err != nil || len(b) != staticKeyBytes {
		return "", ErrOpenVPN
	}
	return hex.EncodeToString(b), nil
}

func StaticKeyPEM(h string) string {
	var b strings.Builder
	b.WriteString(staticBegin + "\n")
	for i := 0; i < len(h); i += 32 {
		b.WriteString(h[i:min(i+32, len(h))] + "\n")
	}
	b.WriteString(staticEnd + "\n")
	return b.String()
}

func cryptV2(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	bs, err := pemBlocks(raw)
	if err != nil || len(bs) != 1 || bs[0].Type != cryptV2Type || len(bs[0].Headers) != 0 ||
		len(bs[0].Bytes) <= staticKeyBytes || len(bs[0].Bytes) > maxCryptV2Bytes {
		return "", ErrOpenVPN
	}
	return base64.StdEncoding.EncodeToString(bs[0].Bytes), nil
}

func CryptV2PEM(b64 string) string {
	b, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return ""
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: cryptV2Type, Bytes: b}))
}
