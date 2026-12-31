package compose

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
	"github.com/popcan-app/popcan/internal/textcap"
)

const maxTitle = 80

type casa struct {
	main, port, scheme, index string
}

type hint struct {
	at     *node
	code   spec.Code
	detail string
}

func (n *node) plain() string {
	if n == nil || n.kind != scalar {
		return ""
	}
	return strings.TrimSpace(n.raw)
}

func (r *reader) readCasa(n *node) {
	if n == nil {
		return
	}
	title := n.get("title")
	r.plan.Title = textcap.Line(title.plain(), maxTitle)
	for _, language := range []string{"custom", "en_US", "en_us", "en_GB", "en"} {
		if r.plan.Title == "" {
			r.plan.Title = textcap.Line(title.get(language).plain(), maxTitle)
		}
	}
	r.plan.Icon = icon(n.get("icon").plain())
	r.casa = casa{
		main: n.get("main").plain(), port: n.get("port_map").plain(),
		scheme: n.get("scheme").plain(), index: n.get("index").plain(),
	}
	r.page(n)
}

func icon(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || len(s) > 500 {
		return ""
	}
	return u.String()
}

func (r *reader) page(n *node) {
	service, ok := r.plan.Service(r.casa.main)
	if !ok && len(r.plan.Services) == 1 {
		service, ok = r.plan.Services[0], true
	}
	if !ok || r.casa.port == "" {
		return
	}
	outer, err := strconv.Atoi(r.casa.port)
	if err != nil {
		r.say(spec.Said, n.get("port_map"), spec.NoPage, r.casa.port)
		return
	}
	candidates := []spec.Service{service}
	for _, s := range r.plan.Services {
		if s.Name != service.Name {
			candidates = append(candidates, s)
		}
	}
	for _, s := range candidates {
		for _, p := range r.ports[s.Name] {
			if p.port.Protocol != "tcp" || p.first == 0 || outer < p.first || outer > p.first+p.port.Last-p.port.First {
				continue
			}
			r.plan.Web = &spec.Web{
				Service: s.Name, Port: p.port.First + outer - p.first, TLS: r.casa.scheme == "https",
				Path: index(r.casa.index), SignIn: spec.SignInPopcan, Open: []string{},
			}
			return
		}
	}
	r.say(spec.Said, n.get("port_map"), spec.NoPage, r.casa.port)
}

func index(s string) string {
	u, err := url.Parse(s)
	if err != nil || s == "" || u.IsAbs() || u.Host != "" || !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") || strings.Contains(s, `\`) || climbs(u.Path) || len(s) > 200 || !printable(s) {
		return "/"
	}
	return s
}

func (r *reader) labels(service string, n *node) {
	r.say(spec.Dropped, n, spec.OwnRules, "labels")
	for _, f := range n.keys {
		value := f.node.plain()
		if value == "" {
			continue
		}
		key := strings.ToLower(f.name)
		switch {
		case strings.HasPrefix(key, "traefik.http.services.") && strings.HasSuffix(key, ".loadbalancer.server.port"):
			if port, err := strconv.Atoi(value); err == nil && port > 0 && port <= 65535 {
				r.hints = append(r.hints, hint{f.at, spec.SuggestPort, service + ":" + value})
			}
		case key == "homepage.name":
			r.hints = append(r.hints, hint{f.at, spec.SuggestTitle, value})
		case key == "homepage.icon":
			r.hints = append(r.hints, hint{f.at, spec.SuggestIcon, value})
		}
	}
}

func (r *reader) suggest() {
	for _, h := range r.hints {
		if h.code == spec.SuggestPort && r.plan.Web != nil || h.code == spec.SuggestTitle && r.plan.Title != "" || h.code == spec.SuggestIcon && r.plan.Icon != "" {
			continue
		}
		r.say(spec.Said, h.at, h.code, h.detail)
	}
}
