package compose

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

var (
	itself     = regexp.MustCompile(`^(?i:(https?)://(?:localhost|127\.0\.0\.1|0\.0\.0\.0|<ip>)(?::([0-9]{1,5}))?)([/?#].*)?$`)
	homeMark   = regexp.MustCompile(`(?i)<ip>`)
	toFill     = regexp.MustCompile(`<[\p{L}_][^<>@]{0,100}>`)
	sampleForm = regexp.MustCompile(`(?i)change[ _-]?(me|this)|please[ _-]?change|^change[ _-]?it$|replace[ _-]?(me|this|with)|some[ _-]?(random|secret)|secret[ _-]?string|^your[ _@.-]`)
)

// values looks at the variables of compose.yaml and of env_file once more, when the page is known: what the owner should give, what is
// only a sample and where the app's own address belongs. What the override says is meant as it stands.
func (r *reader) values(services *node) {
	for i := range r.plan.Services {
		s := &r.plan.Services[i]
		all := services.get(s.Name).get("environment")
		for j := range s.Env {
			v := &s.Env[j]
			n := all.get(v.Name)
			text, plain := v.Value.Plain()
			if n == nil || n.kind != scalar || n.file == OverrideFile || !plain {
				continue
			}
			answer, given := r.vars.Answers[v.Name]
			if n.answered && !given {
				continue
			}
			if toFill.MatchString(homeMark.ReplaceAllString(text, "")) && !strings.Contains(text, "</") {
				if !given {
					r.say(spec.Asks, n, spec.Placeholder, v.Name)
					continue
				}
				v.Value = spec.Plain(answer)
				if code := r.take(v.Value); code != "" {
					r.refuse(n, code, v.Name)
				}
				continue
			}
			if n.answered {
				continue
			}
			if own := r.ownAddress(s.Name, v.Name, text); own != nil {
				v.Value = own
				r.say(spec.Said, n, spec.AddressHere, v.Name)
			} else if homeMark.MatchString(text) || sampleForm.MatchString(text) {
				r.say(spec.Said, n, spec.SampleValue, v.Name)
			}
		}
	}
}

// ownAddress is the value of a variable with the app's address in it, and nil when it names something else.
func (r *reader) ownAddress(service, name, value string) spec.Text {
	name = strings.ToUpper(name)
	about := func(word string) bool { return strings.Contains(name, word) }
	if r.plan.Web == nil || about("INTERNAL") || !slices.ContainsFunc([]string{"URL", "ORIGIN", "DOMAIN"}, about) {
		return nil
	}
	if m := itself.FindStringSubmatch(value); m != nil && r.opens(service, m[1], m[2]) {
		return append(spec.Text{{Address: spec.AddressWhole}}, spec.Plain(m[3])...)
	}
	parts := homeMark.Split(value, -1)
	if len(parts) == 1 {
		return nil
	}
	out := spec.Plain(parts[0])
	for _, p := range parts[1:] {
		out = append(append(out, spec.Part{Address: spec.AddressHost}), spec.Plain(p)...)
	}
	return out
}

// opens says whether a port is the one of the page: outside for every service, inside only for its own.
func (r *reader) opens(service, scheme, port string) bool {
	if port == "" {
		port = map[bool]string{true: "443", false: "80"}[strings.EqualFold(scheme, "https")]
	}
	w := r.plan.Web
	if service == w.Service && port == strconv.Itoa(w.Port) {
		return true
	}
	return slices.ContainsFunc(r.ports[w.Service], func(p published) bool {
		return p.first > 0 && p.port.Protocol == "tcp" && w.Port >= p.port.First && w.Port <= p.port.Last &&
			port == strconv.Itoa(p.first+w.Port-p.port.First)
	})
}
