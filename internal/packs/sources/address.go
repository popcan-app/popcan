package sources

import (
	"net"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/popcan-app/popcan/internal/packs/packfile"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/textcap"
)

const maxName = 40

type address struct {
	text string
	web  bool
	ssh  skills.Target
	host string
	port int
	path string
}

func parseAddress(s string) (address, error) {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(strings.ToLower(s), "https://") {
		t, err := skills.ParseRemoteURL(strings.TrimRight(s, "/"))
		if err != nil {
			return address{}, ErrInvalid
		}
		t.Host = strings.ToLower(t.Host)
		return address{text: t.Endpoint(), ssh: t, host: t.Host, port: t.Port, path: strings.Trim(t.Path, "/")}, nil
	}
	u, err := url.Parse(s)
	if err != nil || len(s) > skills.MaxRemoteURL || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.EscapedPath() != u.Path {
		return address{}, ErrInvalid
	}
	host, port := strings.ToLower(u.Hostname()), 443
	path := strings.Trim(u.Path, "/")
	probe := host
	if strings.Contains(host, ":") {
		probe = "[" + host + "]"
	}
	if p := u.Port(); p != "" {
		if port, err = strconv.Atoi(p); err != nil || port < 1 || port > 65535 {
			return address{}, ErrInvalid
		}
	}
	// The mirror's reader knows which hosts and paths are sound.
	if _, err := skills.ParseRemoteURL("ssh://git@" + probe + "/" + path); err != nil || path == "" {
		return address{}, ErrInvalid
	}
	text := "https://" + probe
	if port != 443 {
		text += ":" + strconv.Itoa(port)
	}
	return address{text: text + "/" + path, web: true, host: host, port: port, path: path}, nil
}

// overSSH is the same repository as its host names it for a key.
func (a address) overSSH() (address, error) {
	if !a.web {
		return a, nil
	}
	if strings.Contains(a.host, ":") || !strings.Contains(a.path, "/") {
		return parseAddress("ssh://git@" + net.JoinHostPort(a.host, "22") + "/" + a.path)
	}
	return parseAddress("git@" + a.host + ":" + a.path)
}

func (a address) dial() string { return net.JoinHostPort(a.host, strconv.Itoa(a.port)) }

func (a address) repository() string { return strings.TrimSuffix(a.path, ".git") }

func (a address) same(b address) bool {
	return a.host == b.host && a.repository() == b.repository() && (a.port == b.port || a.web != b.web)
}

var alike = map[rune]rune{
	'0': 'o', '1': 'l', '3': 'e', '5': 's', '|': 'l', 'ı': 'l', 'i': 'l', 'j': 'l',
	'а': 'a', 'в': 'b', 'е': 'e', 'к': 'k', 'м': 'm', 'н': 'h', 'о': 'o', 'п': 'n', 'р': 'p', 'с': 'c', 'т': 't', 'у': 'y', 'х': 'x', 'і': 'l', 'ј': 'l', 'ѕ': 's', 'ԛ': 'q', 'ԝ': 'w', 'ԁ': 'd', 'һ': 'h', 'ӏ': 'l', 'ц': 'u', 'ү': 'y', 'э': 'e', 'г': 'r', 'и': 'u',
	'α': 'a', 'β': 'b', 'γ': 'y', 'ε': 'e', 'η': 'n', 'ι': 'l', 'κ': 'k', 'μ': 'm', 'ν': 'v', 'ο': 'o', 'π': 'n', 'ρ': 'p', 'σ': 'o', 'ς': 'c', 'τ': 't', 'υ': 'u', 'χ': 'x', 'ϲ': 'c', 'ω': 'w',
	'ɑ': 'a', 'ɡ': 'g', 'ɩ': 'l', 'ո': 'n', 'ս': 'u', 'օ': 'o', 'ք': 'p',
}

func fold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFKD.String(strings.ToLower(norm.NFKC.String(s))) {
		if to, ok := alike[r]; ok {
			r = to
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return strings.ReplaceAll(b.String(), "rn", "m")
}

func cleanName(s string) (string, error) {
	s = strings.TrimSpace(s)
	key := fold(s)
	if s == "" || key == "" || textcap.Line(s, maxName) != s || strings.Contains(key, fold("Popcan")) || key == fold(packfile.CommunityName) {
		return "", ErrInvalid
	}
	return s, nil
}
