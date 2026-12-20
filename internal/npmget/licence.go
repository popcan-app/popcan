package npmget

import (
	"encoding/json"
	"strings"
)

const (
	maxLicence      = 256
	maxLicenceDepth = 16
)

// Licences a package may carry; an expression passes when it can be read as one of them.
var Licences = []string{"MIT", "ISC", "BSD-2-Clause", "BSD-3-Clause", "Apache-2.0", "0BSD"}

func allowedID(id string) bool {
	for _, l := range Licences {
		if strings.EqualFold(id, l) {
			return true
		}
	}
	return false
}

// LicenceOK reads what a package.json says of its licence, an SPDX expression or the old forms
// ({"type": …} and a list of them, any one of which applies), and says whether it allows the package.
func LicenceOK(license, licenses json.RawMessage) (string, bool) {
	var text string
	if json.Unmarshal(license, &text) == nil && text != "" {
		return text, expressionOK(text)
	}
	var one struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(license, &one) == nil && one.Type != "" {
		return one.Type, expressionOK(one.Type)
	}
	var many []struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(licenses, &many) == nil && len(many) > 0 && len(many) <= 8 {
		names := make([]string, 0, len(many))
		ok := false
		for _, l := range many {
			names = append(names, l.Type)
			ok = ok || l.Type != "" && expressionOK(l.Type)
		}
		return strings.Join(names, " OR "), ok
	}
	return "", false
}

// expressionOK evaluates an SPDX expression with AND, OR and parentheses. WITH, LicenseRef and anything
// it cannot read do not pass.
func expressionOK(s string) bool {
	if len(s) > maxLicence {
		return false
	}
	p := &licenceParser{toks: licenceTokens(s)}
	ok, good := p.or(0)
	return good && p.at == len(p.toks) && ok
}

func licenceTokens(s string) []string {
	var out []string
	cur := strings.Builder{}
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		switch r {
		case '(', ')':
			flush()
			out = append(out, string(r))
		case ' ', '\t':
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

type licenceParser struct {
	toks []string
	at   int
}

func (p *licenceParser) peek() string {
	if p.at < len(p.toks) {
		return p.toks[p.at]
	}
	return ""
}

func (p *licenceParser) or(depth int) (ok, good bool) {
	ok, good = p.and(depth)
	for good && strings.EqualFold(p.peek(), "OR") {
		p.at++
		r, g := p.and(depth)
		ok, good = ok || r, g
	}
	return ok, good
}

func (p *licenceParser) and(depth int) (ok, good bool) {
	ok, good = p.atom(depth)
	for good && strings.EqualFold(p.peek(), "AND") {
		p.at++
		r, g := p.atom(depth)
		ok, good = ok && r, g
	}
	return ok, good
}

func (p *licenceParser) atom(depth int) (ok, good bool) {
	if depth > maxLicenceDepth {
		return false, false
	}
	t := p.peek()
	switch {
	case t == "(":
		p.at++
		ok, good = p.or(depth + 1)
		if !good || p.peek() != ")" {
			return false, false
		}
		p.at++
		return ok, true
	case t == "" || t == ")" || strings.EqualFold(t, "AND") || strings.EqualFold(t, "OR") || strings.EqualFold(t, "WITH"):
		return false, false
	}
	p.at++
	if strings.EqualFold(p.peek(), "WITH") {
		p.at += 2
		return false, p.at <= len(p.toks)
	}
	return allowedID(t), true
}
