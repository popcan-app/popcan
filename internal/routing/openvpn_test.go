package routing

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"
)

type ovpnFixture struct {
	ca, cert, key, static, cryptV2 string
}

func newOVPNFixture(t testing.TB) ovpnFixture {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "vpn.example.com"}, NotBefore: time.Unix(0, 0), NotAfter: time.Unix(4e9, 0)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	kd, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	sk := make([]byte, 256)
	_, _ = rand.Read(sk)
	v2 := make([]byte, 300)
	_, _ = rand.Read(v2)
	return ovpnFixture{
		ca:      string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		cert:    string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		key:     string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: kd})),
		static:  "#\n# 2048 bit OpenVPN static key\n#\n" + StaticKeyPEM(hex.EncodeToString(sk)),
		cryptV2: string(pem.EncodeToMemory(&pem.Block{Type: "OpenVPN tls-crypt-v2 client key", Bytes: v2})),
	}
}

func (f ovpnFixture) profile(extra string) string {
	return "client\ndev tun\nproto udp\nremote vpn.example.com 1194\nremote 192.0.2.7 443 tcp\nnobind\npersist-key\npersist-tun\n" +
		"remote-cert-tls server\ncipher AES-256-GCM\nauth SHA256\nkey-direction 1\nverb 3\n" + extra +
		"<ca>\n" + f.ca + "</ca>\n<cert>\n" + f.cert + "</cert>\n<key>\n" + f.key + "</key>\n<tls-auth>\n" + f.static + "</tls-auth>\n"
}

func TestParseOpenVPN(t *testing.T) {
	f := newOVPNFixture(t)
	o, err := ParseOpenVPN(f.profile("data-ciphers AES-256-GCM:CHACHA20-POLY1305\ndhcp-option DNS 10.8.0.1\nverify-x509-name \"vpn.example.com\" name\ntun-mtu 1400\nkeepalive 10 60\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Remotes) != 2 || o.Remotes[0] != (OpenVPNRemote{Host: "vpn.example.com", Port: 1194, Proto: "udp"}) || o.Remotes[1] != (OpenVPNRemote{Host: "192.0.2.7", Port: 443, Proto: "tcp"}) {
		t.Fatalf("remotes %+v", o.Remotes)
	}
	if o.CA == "" || o.Cert == "" || o.Key == "" || len(o.TLSAuth) != 512 || o.KeyDirection != "1" || !o.RemoteCertTLS {
		t.Fatalf("parsed %+v", o)
	}
	if o.Cipher != "AES-256-GCM" || o.Auth != "SHA256" || len(o.DataCiphers) != 2 || o.VerifyX509Name != "vpn.example.com" || o.VerifyX509Type != "name" {
		t.Fatalf("parsed %+v", o)
	}
	if len(o.DNS) != 1 || o.DNS[0] != "10.8.0.1" || o.MTU != 1400 || o.Ping != 10 || o.PingRestart != 60 || o.AuthUserPass {
		t.Fatalf("parsed %+v", o)
	}
	if !strings.Contains(StaticKeyPEM(o.TLSAuth), staticBegin) {
		t.Fatal("static key render")
	}
}

func TestParseOpenVPNVariants(t *testing.T) {
	f := newOVPNFixture(t)
	base := "client\ndev tun0\nremote vpn.example.com\n<ca>\n" + f.ca + "</ca>\n"
	cases := map[string]struct {
		text string
		want error
		ok   func(OpenVPN) bool
	}{
		"login only": {text: base + "auth-user-pass\n", ok: func(o OpenVPN) bool {
			return o.AuthUserPass && o.Remotes[0].Port == 1194 && o.Remotes[0].Proto == "udp"
		}},
		"login file name ignored": {text: base + "auth-user-pass creds.txt\n", ok: func(o OpenVPN) bool { return o.AuthUserPass }},
		"inline login": {text: base + "<auth-user-pass>\nuser@example.com\nhunter2\n</auth-user-pass>\n", ok: func(o OpenVPN) bool {
			return o.AuthUserPass && o.InlineUsername == "user@example.com" && o.InlinePassword == "hunter2"
		}},
		"global port and proto": {text: "port 443\nproto tcp-client\n" + base + "auth-user-pass\n", ok: func(o OpenVPN) bool {
			return o.Remotes[0].Port == 443 && o.Remotes[0].Proto == "tcp"
		}},
		"tls-crypt":              {text: base + "auth-user-pass\n<tls-crypt>\n" + f.static + "</tls-crypt>\n", ok: func(o OpenVPN) bool { return len(o.TLSCrypt) == 512 }},
		"tls-crypt-v2":           {text: base + "auth-user-pass\n<tls-crypt-v2>\n" + f.cryptV2 + "</tls-crypt-v2>\n", ok: func(o OpenVPN) bool { return CryptV2PEM(o.TLSCryptV2) == f.cryptV2 }},
		"comp-lzo":               {text: base + "auth-user-pass\ncomp-lzo no\n", ok: func(o OpenVPN) bool { return o.Compress == "comp-lzo no" }},
		"comment after":          {text: base + "auth-user-pass # creds\n", ok: func(o OpenVPN) bool { return o.AuthUserPass }},
		"dashes":                 {text: base + "--auth-user-pass\n", ok: func(o OpenVPN) bool { return o.AuthUserPass }},
		"unknown ignored":        {text: base + "auth-user-pass\nsetenv CLIENT_CERT 0\nresolv-retry infinite\nscript-security 3\n", ok: func(o OpenVPN) bool { return o.AuthUserPass }},
		"crlf":                   {text: strings.ReplaceAll(base+"auth-user-pass\n", "\n", "\r\n"), ok: func(o OpenVPN) bool { return o.AuthUserPass }},
		"no remote":              {text: "client\n<ca>\n" + f.ca + "</ca>\nauth-user-pass\n", want: ErrOpenVPN},
		"no ca":                  {text: "remote vpn.example.com\nauth-user-pass\n", want: ErrOpenVPN},
		"no credentials":         {text: base, want: ErrOpenVPN},
		"cert without key":       {text: base + "<cert>\n" + f.cert + "</cert>\n", want: ErrOpenVPN},
		"two tls keys":           {text: base + "auth-user-pass\n<tls-auth>\n" + f.static + "</tls-auth>\n<tls-crypt>\n" + f.static + "</tls-crypt>\n", want: ErrOpenVPN},
		"script":                 {text: base + "auth-user-pass\nup /bin/sh\n", want: ErrOpenVPNUnsupported},
		"script dashes":          {text: base + "auth-user-pass\n--route-up /bin/sh\n", want: ErrOpenVPNUnsupported},
		"plugin":                 {text: base + "auth-user-pass\nplugin /lib/x.so\n", want: ErrOpenVPNUnsupported},
		"management":             {text: base + "auth-user-pass\nmanagement-client-auth\n", want: ErrOpenVPNUnsupported},
		"file ca":                {text: "remote vpn.example.com\nca /etc/ca.crt\nauth-user-pass\n", want: ErrOpenVPNUnsupported},
		"tap":                    {text: base + "auth-user-pass\ndev tap\n", want: ErrOpenVPNUnsupported},
		"proxy":                  {text: base + "auth-user-pass\nhttp-proxy proxy.example.com 8080\n", want: ErrOpenVPNUnsupported},
		"connection block":       {text: base + "auth-user-pass\n<connection>\nremote a.example.com\n</connection>\n", want: ErrOpenVPNUnsupported},
		"encrypted key":          {text: base + "<cert>\n" + f.cert + "</cert>\n<key>\n-----BEGIN ENCRYPTED PRIVATE KEY-----\nAAAA\n-----END ENCRYPTED PRIVATE KEY-----\n</key>\n", want: ErrOpenVPNUnsupported},
		"server mode":            {text: base + "auth-user-pass\nmode server\n", want: ErrOpenVPNUnsupported},
		"bad host":               {text: "remote vpn_example!\n<ca>\n" + f.ca + "</ca>\nauth-user-pass\n", want: ErrOpenVPN},
		"option host":            {text: "remote -x\n<ca>\n" + f.ca + "</ca>\nauth-user-pass\n", want: ErrOpenVPN},
		"bad port":               {text: "remote vpn.example.com 70000\n<ca>\n" + f.ca + "</ca>\nauth-user-pass\n", want: ErrOpenVPN},
		"bad proto":              {text: "remote vpn.example.com 1194 sctp\n<ca>\n" + f.ca + "</ca>\nauth-user-pass\n", want: ErrOpenVPNUnsupported},
		"unclosed block":         {text: base + "auth-user-pass\n<key>\nAAAA\n", want: ErrOpenVPN},
		"stray close":            {text: base + "auth-user-pass\n</key>\n", want: ErrOpenVPN},
		"duplicate block":        {text: base + "auth-user-pass\n<ca>\n" + f.ca + "</ca>\n", want: ErrOpenVPN},
		"garbage ca":             {text: "remote vpn.example.com\nauth-user-pass\n<ca>\nnot a cert\n</ca>\n", want: ErrOpenVPN},
		"short static key":       {text: base + "auth-user-pass\n<tls-auth>\n" + staticBegin + "\nabcd\n" + staticEnd + "\n</tls-auth>\n", want: ErrOpenVPN},
		"cipher injection":       {text: base + "auth-user-pass\ncipher \"AES\nup /bin/sh\"\n", want: ErrOpenVPN},
		"cipher with space":      {text: base + "auth-user-pass\ncipher \"AES 256\"\n", want: ErrOpenVPN},
		"x509 name with quote":   {text: base + "auth-user-pass\nverify-x509-name 'a\"b'\n", want: ErrOpenVPN},
		"unterminated quote":     {text: base + "auth-user-pass\nverify-x509-name \"abc\n", want: ErrOpenVPN},
		"key direction":          {text: base + "auth-user-pass\nkey-direction 2\n", want: ErrOpenVPN},
		"inline login newline":   {text: base + "<auth-user-pass>\nuser\npass\nextra\n</auth-user-pass>\n", want: ErrOpenVPN},
		"nul":                    {text: base + "auth-user-pass\x00\n", want: ErrOpenVPN},
		"too big":                {text: base + "auth-user-pass\n" + strings.Repeat("# x\n", MaxOpenVPNProfile/4), want: ErrOpenVPN},
		"too many remotes":       {text: strings.Repeat("remote vpn.example.com\n", maxOVPNRemotes+1) + "<ca>\n" + f.ca + "</ca>\nauth-user-pass\n", want: ErrOpenVPN},
		"ping out of range":      {text: base + "auth-user-pass\nping 0\n", want: ErrOpenVPN},
		"dns not an ip":          {text: base + "auth-user-pass\ndhcp-option DNS dns.example.com\n", want: ErrOpenVPN},
		"remote cert tls client": {text: base + "auth-user-pass\nremote-cert-tls client\n", want: ErrOpenVPN},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			o, err := ParseOpenVPN(c.text)
			if c.want != nil {
				if !errors.Is(err, c.want) {
					t.Fatalf("got %v want %v", err, c.want)
				}
				return
			}
			if err != nil || !c.ok(o) {
				t.Fatalf("%v %+v", err, o)
			}
		})
	}
}

func TestOVPNTokens(t *testing.T) {
	for in, want := range map[string][]string{
		`a b  c`:            {"a", "b", "c"},
		`a "b c" d`:         {"a", "b c", "d"},
		`a 'b "c' d`:        {"a", `b "c`, "d"},
		`a b\ c`:            {"a", "b c"},
		`a "b\"c"`:          {"a", `b"c`},
		"a # comment":       {"a"},
		"a ; comment":       {"a"},
		`a b#c`:             {"a", "b#c"},
		`verify "" subject`: {"verify", "", "subject"},
	} {
		got, err := ovpnTokens(in)
		if err != nil || strings.Join(got, "|") != strings.Join(want, "|") || len(got) != len(want) {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{`a "b`, `a 'b`, `a b\`, "a \x01", strings.Repeat("a ", maxOVPNTokens+1), "a " + strings.Repeat("b", maxOVPNToken+1)} {
		if _, err := ovpnTokens(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
}

func FuzzParseOpenVPN(f *testing.F) {
	fx := newOVPNFixture(f)
	f.Add(fx.profile(""))
	f.Add(fx.profile("dhcp-option DNS 10.8.0.1\nverify-x509-name \"CN=vpn.example.com\" subject\ndata-ciphers AES-256-GCM\n"))
	f.Add("remote vpn.example.com 1194 udp\nauth-user-pass\n<ca>\n" + fx.ca + "</ca>\n<tls-crypt-v2>\n" + fx.cryptV2 + "</tls-crypt-v2>\n")
	f.Add("remote a\n<auth-user-pass>\nu\np\n</auth-user-pass>\n")
	f.Add("cipher 'x y' \"z\\\"\" ; c\n")
	f.Fuzz(func(t *testing.T, text string) {
		o, err := ParseOpenVPN(text)
		if err != nil {
			if !errors.Is(err, ErrOpenVPN) && !errors.Is(err, ErrOpenVPNUnsupported) {
				t.Fatalf("unexpected error %v", err)
			}
			return
		}
		if len(o.Remotes) == 0 || o.CA == "" || (o.Cert == "") != (o.Key == "") {
			t.Fatalf("incomplete profile accepted %+v", o)
		}
		single := []string{o.Cipher, o.CipherFallback, o.Auth, o.TLSCipher, o.TLSCipherSuites, o.TLSVersionMin, o.TLSVersionMax, o.VerifyX509Type, o.KeyDirection, o.Compress, o.TLSAuth, o.TLSCrypt, o.TLSCryptV2}
		single = append(single, o.DataCiphers...)
		single = append(single, o.DNS...)
		for _, r := range o.Remotes {
			single = append(single, r.Host, r.Proto)
			if !validOVPNHost(r.Host) || r.Port < 1 || r.Port > 65535 {
				t.Fatalf("remote %+v", r)
			}
		}
		for _, s := range single {
			if strings.ContainsAny(s, " \t\r\n\"'\\#;") && !strings.HasPrefix(s, "comp") && !strings.HasPrefix(s, "compress") {
				t.Fatalf("unsafe token %q", s)
			}
		}
		if !x509NameOK(o.VerifyX509Name) && o.VerifyX509Name != "" {
			t.Fatalf("x509 name %q", o.VerifyX509Name)
		}
		if o.AuthUserPass && o.InlineUsername != "" && !ValidLogin(o.InlineUsername, o.InlinePassword) {
			t.Fatal("inline login")
		}
		again, err := ParseOpenVPN(text)
		if err != nil || again.CA != o.CA || len(again.Remotes) != len(o.Remotes) {
			t.Fatal("not deterministic")
		}
	})
}
