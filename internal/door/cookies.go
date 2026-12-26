package door

import (
	"net/url"
	"strings"
	"sync"

	"github.com/popcan-app/popcan/internal/auth"
)

const maxOwnCookies = 4096

var phpName = strings.NewReplacer(".", "_", " ", "_", "[", "_")

// plainName is one spelling of all that some app reads as the same name: PHP and others decode %xx, PHP makes _ of some
// signs and stops at a zero, and .NET knows no upper and lower case.
func plainName(name string) string {
	name, _, _ = strings.Cut(name, "%00")
	if s, err := url.QueryUnescape(name); err == nil {
		name = s
	}
	return phpName.Replace(strings.ToLower(strings.TrimSpace(name)))
}

func sameName(a, b string) bool { return plainName(a) == plainName(b) }

func ofPopcan(name string) bool {
	name = strings.ToLower(name)
	name = strings.TrimPrefix(strings.TrimPrefix(name, "__host-"), "__secure-")
	return strings.HasPrefix(name, "popcan_")
}

// ofApp makes a cookie of an app one of its own address only. One that Popcan's own would be is dropped, also one
// without a name, whose value a browser sends as if it had one.
func ofApp(line string, secure bool) (name, value, out string, ok bool) {
	parts := strings.Split(line, ";")
	name, value, ok = strings.Cut(parts[0], "=")
	name, value = strings.TrimSpace(name), strings.TrimSpace(value)
	if !ok || name == "" || ofPopcan(name) {
		return "", "", "", false
	}
	keep := []string{name + "=" + value}
	has := false
	for _, p := range parts[1:] {
		p = strings.TrimSpace(p)
		key, _, _ := strings.Cut(p, "=")
		switch key = strings.TrimSpace(key); {
		case p == "", strings.EqualFold(key, "Domain"):
			continue
		case strings.EqualFold(key, "Secure"):
			has = true
		}
		keep = append(keep, p)
	}
	if secure && !has {
		keep = append(keep, "Secure")
	}
	return name, value, strings.Join(keep, "; "), true
}

// ownCookies remembers what apps set through the door. A script of a neighbour can give the whole domain a cookie; when a
// name comes twice, only what this app itself gave this browser is passed on.
type ownCookies struct {
	mu   sync.Mutex
	set  map[string]bool
	ring []string
	at   int
}

func ownKey(browser, name, value string) string {
	return auth.HashToken(browser + "\n" + name + "\n" + value)
}

func (o *ownCookies) note(browser, name, value string) {
	if browser == "" {
		return
	}
	key := ownKey(browser, name, value)
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.set == nil {
		o.set, o.ring = map[string]bool{}, make([]string, maxOwnCookies)
	}
	if o.set[key] {
		return
	}
	delete(o.set, o.ring[o.at])
	o.set[key], o.ring[o.at] = true, key
	o.at = (o.at + 1) % maxOwnCookies
}

func (o *ownCookies) gave(browser, name, value string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.set[ownKey(browser, name, value)]
}

func (o *ownCookies) pass(browser string, lines []string) string {
	type pair struct{ name, value, text string }
	var all []pair
	times := map[string]int{}
	for p := range strings.SplitSeq(strings.Join(lines, ";"), ";") {
		p = strings.TrimSpace(p)
		name, value, _ := strings.Cut(p, "=")
		name, value = strings.TrimSpace(name), strings.TrimSpace(value)
		if p == "" || ofPopcan(name) {
			continue
		}
		times[plainName(name)]++
		all = append(all, pair{name, value, p})
	}
	var out []string
	for _, p := range all {
		if times[plainName(p.name)] == 1 || o.gave(browser, p.name, p.value) {
			out = append(out, p.text)
		}
	}
	return strings.Join(out, "; ")
}
