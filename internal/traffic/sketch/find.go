package sketch

import (
	"math"
	"regexp"
	"strings"
)

// Secret is a credential found in a text that should hold none.
type Secret struct {
	Line  int
	Kind  string
	Value string
}

const maxSecrets = 20

var (
	pemKey    = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]{0,40}PRIVATE KEY(?: BLOCK)?-----`)
	jwtLike   = regexp.MustCompile(`eyJ[A-Za-z0-9_=-]+\.[A-Za-z0-9_=-]+\.[A-Za-z0-9_=-]*`)
	bearer    = regexp.MustCompile(`(?i)\bbearer[ \t]+([A-Za-z0-9._~+/=-]{20,})`)
	ownToken  = regexp.MustCompile(`\bpc[su]?_[A-Za-z0-9_-]{20,}`)
	knownKeys = regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{40,}|glpat-[A-Za-z0-9_-]{20,}|sk-[A-Za-z0-9_-]{32,}|AKIA[0-9A-Z]{16}|xox[abeprs]-[A-Za-z0-9-]{20,}|AIza[A-Za-z0-9_-]{35})`)
	assigned  = regexp.MustCompile("([A-Za-z_][A-Za-z0-9_-]{0,63})[\"']?[ \t]*[:=][ \t]*[\"'`]([A-Za-z0-9+/=_.~-]{16,512})[\"'`]")
	solid     = regexp.MustCompile(`[A-Za-z0-9]{16,}`)
)

// random says whether a literal looks made by a machine: a long run of letters and digits with little repetition.
func random(s string) bool {
	for _, run := range solid.FindAllString(s, -1) {
		if !strings.ContainsAny(run, "0123456789") || strings.Trim(run, "0123456789") == "" {
			continue
		}
		counts := map[byte]int{}
		for i := range len(run) {
			counts[run[i]]++
		}
		bits := 0.0
		for _, n := range counts {
			p := float64(n) / float64(len(run))
			bits -= p * math.Log2(p)
		}
		if bits >= 3 {
			return true
		}
	}
	return false
}

// FindSecrets finds credentials written into a file: private keys, tokens, and literals that look random under a name
// SecretKey knows. It answers at most 20.
func FindSecrets(text string) []Secret {
	var out []Secret
	for i, line := range strings.Split(text, "\n") {
		add := func(kind, value string) {
			if len(out) < maxSecrets {
				out = append(out, Secret{Line: i + 1, Kind: kind, Value: value})
			}
		}
		if m := pemKey.FindString(line); m != "" {
			add("a private key", m)
			continue
		}
		was := len(out)
		for _, m := range jwtLike.FindAllString(line, -1) {
			if isJWT(m) {
				add("a token", m)
			}
		}
		for _, m := range bearer.FindAllStringSubmatch(line, -1) {
			if random(m[1]) {
				add("a token", m[1])
			}
		}
		for _, m := range ownToken.FindAllString(line, -1) {
			add("a token of Popcan", m)
		}
		for _, m := range knownKeys.FindAllString(line, -1) {
			add("an access key", m)
		}
		if len(out) > was {
			continue
		}
		for _, m := range assigned.FindAllStringSubmatch(line, -1) {
			if SecretKey(m[1]) && random(m[2]) {
				add("a secret in "+m[1], m[2])
			}
		}
	}
	return out
}
