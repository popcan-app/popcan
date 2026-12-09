package openvpn

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/exits"
	"github.com/popcan-app/popcan/internal/routing"
)

const (
	configName = "profile.ovpn"
	authName   = "login"
	sockName   = "sock"
)

func validSpec(s exits.Spec) bool {
	o := s.OpenVPN
	if s.Kind != exits.KindOpenVPN || len(o.Remotes) == 0 || o.CA == "" || (o.Cert == "") != (o.Key == "") || (o.Cert == "" && !o.AuthUserPass) {
		return false
	}
	text := renderProfile(o)
	login := ""
	if o.AuthUserPass {
		login = "auth-user-pass\n"
	}
	again, err := routing.ParseOpenVPN(text + login)
	return err == nil && again.AuthUserPass == o.AuthUserPass && renderProfile(again) == text
}

func safeDir(dir string) bool {
	return dir != "" && !strings.ContainsAny(dir, "\"\\\n\r\x00 ")
}

func render(o routing.OpenVPN, dir string, login bool) string {
	var b strings.Builder
	line := func(parts ...string) {
		b.WriteString(strings.Join(parts, " "))
		b.WriteByte('\n')
	}
	line("client")
	line("dev", "tun")
	line("dev-type", "tun")
	line("dev-node", `"unix:`+dir+"/"+ChildName+`"`)
	line("script-security", "2")
	line("dns-updown", "disable")
	line("disable-dco")
	line("nobind")
	line("persist-key")
	line("resolv-retry", "infinite")
	line("connect-retry", "5", "300")
	line("auth-retry", "none")
	line("verb", "3")
	line("suppress-timestamps")
	if login {
		line("auth-user-pass", `"`+dir+"/"+authName+`"`)
		line("auth-nocache")
	}
	b.WriteString(renderProfile(o))
	return b.String()
}

func renderProfile(o routing.OpenVPN) string {
	var b strings.Builder
	line := func(parts ...string) {
		b.WriteString(strings.Join(parts, " "))
		b.WriteByte('\n')
	}
	for _, r := range o.Remotes {
		line("remote", r.Host, strconv.Itoa(r.Port), r.Proto)
	}
	if o.RemoteRandom {
		line("remote-random")
	}
	if o.RemoteCertTLS {
		line("remote-cert-tls", "server")
	}
	if o.VerifyX509Name != "" {
		parts := []string{"verify-x509-name", `"` + o.VerifyX509Name + `"`}
		if o.VerifyX509Type != "" {
			parts = append(parts, o.VerifyX509Type)
		}
		line(parts...)
	}
	opt := func(name, v string) {
		if v != "" {
			line(name, v)
		}
	}
	opt("cipher", o.Cipher)
	if len(o.DataCiphers) > 0 {
		line("data-ciphers", strings.Join(o.DataCiphers, ":"))
	}
	opt("data-ciphers-fallback", o.CipherFallback)
	opt("auth", o.Auth)
	opt("tls-cipher", o.TLSCipher)
	opt("tls-ciphersuites", o.TLSCipherSuites)
	opt("tls-version-min", o.TLSVersionMin)
	opt("tls-version-max", o.TLSVersionMax)
	if o.Compress != "" {
		line(o.Compress)
	}
	if o.MTU > 0 {
		line("tun-mtu", strconv.Itoa(o.MTU))
	}
	ping, restart := o.Ping, o.PingRestart
	if ping == 0 && restart == 0 {
		ping, restart = 10, 60
	}
	if ping > 0 {
		line("ping", strconv.Itoa(ping))
	}
	if restart > 0 {
		line("ping-restart", strconv.Itoa(restart))
	}
	for _, d := range o.DNS {
		kind := "DNS"
		if strings.Contains(d, ":") {
			kind = "DNS6"
		}
		line("dhcp-option", kind, d)
	}
	opt("key-direction", o.KeyDirection)
	block := func(tag, body string) {
		if body != "" {
			b.WriteString("<" + tag + ">\n" + body + "</" + tag + ">\n")
		}
	}
	block("ca", o.CA)
	block("cert", o.Cert)
	block("extra-certs", o.ExtraCerts)
	block("key", o.Key)
	if o.TLSAuth != "" {
		block("tls-auth", routing.StaticKeyPEM(o.TLSAuth))
	}
	if o.TLSCrypt != "" {
		block("tls-crypt", routing.StaticKeyPEM(o.TLSCrypt))
	}
	if o.TLSCryptV2 != "" {
		block("tls-crypt-v2", routing.CryptV2PEM(o.TLSCryptV2))
	}
	return b.String()
}

func fingerprint(s exits.Spec) string {
	h := sha256.New()
	h.Write([]byte(render(s.OpenVPN, "/", s.OpenVPN.AuthUserPass)))
	for _, v := range []string{s.Login.Username, s.Login.Password} {
		h.Write([]byte{0})
		h.Write([]byte(v))
	}
	return hex.EncodeToString(h.Sum(nil))
}
