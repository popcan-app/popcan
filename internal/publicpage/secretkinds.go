package publicpage

import (
	"regexp"
	"slices"
	"strings"
)

const maxScript = 8 << 20

var (
	secretText  = regexp.MustCompile("(?i)\\btype[\"']?\\s*[=:]\\s*\\{?\\s*[\"'`]?password\\b")
	secretToken = regexp.MustCompile(`(?i)\b(?:(current|new)-password|cc-(?:number|csc|exp))\b`)
)

type kinds map[string]bool

func (k kinds) token(text string) {
	for _, m := range secretToken.FindAllStringSubmatch(text, -1) {
		if m[1] != "" {
			k[SecretPassword] = true
		} else {
			k[SecretCard] = true
		}
	}
}

// SecretKinds are what a page's script asks a visitor for: a password, a card. A field whose type cannot be told from the
// script counts as one that asks for both.
func SecretKinds(script string) []string {
	k := kinds{}
	if !k.read(script) {
		k[SecretPassword], k[SecretCard] = true, true
	}
	out := []string{}
	for _, kind := range []string{SecretPassword, SecretCard} {
		if k[kind] {
			out = append(out, kind)
		}
	}
	return out
}

func (k kinds) read(script string) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	t, ok := readScript(script)
	if ok {
		t.fields(k)
	}
	return ok
}

func isPassword(texts []string) bool {
	return slices.ContainsFunc(texts, func(s string) bool { return strings.EqualFold(strings.TrimSpace(s), "password") })
}
