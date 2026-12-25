package compose

import (
	"cmp"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/serverapps/spec"
)

type published struct {
	port   spec.Port
	first  int
	at     *node
	detail string
}

func span(s string) (first, last int, ok bool) {
	a, b, ranged := strings.Cut(s, "-")
	if !ranged {
		b = a
	}
	first, err1 := strconv.Atoi(a)
	last, err2 := strconv.Atoi(b)
	return first, last, err1 == nil && err2 == nil && first > 0 && last >= first && last <= 65535 && last-first < maxPorts
}

func sortPorts(ports []spec.Port) {
	slices.SortFunc(ports, func(a, b spec.Port) int {
		return cmp.Or(cmp.Compare(a.First, b.First), cmp.Compare(a.Last, b.Last), cmp.Compare(a.Protocol, b.Protocol))
	})
}

func (r *reader) readPorts(s *spec.Service, n *node) {
	for _, item := range r.items(n) {
		inner, outer, protocol := "", "", ""
		if item.kind == mapping {
			text := func(to *string) func(*node) { return func(n *node) { *to, _ = r.word(n) } }
			r.each(item, map[string]func(*node){
				"target": text(&inner), "published": text(&outer), "protocol": text(&protocol),
				"mode":         r.drop(spec.PortClosed, "mode"),
				"host_ip":      r.drop(spec.PortClosed, "host_ip"),
				"name":         r.drop(spec.PortClosed, "name"),
				"app_protocol": r.drop(spec.PortClosed, "app_protocol"),
			})
			if inner == "" {
				r.refuse(item, spec.Missing, "target")
				continue
			}
		} else {
			v, ok := r.word(item)
			if !ok {
				continue
			}
			var rest string
			rest, protocol, _ = strings.Cut(v, "/")
			if i := strings.LastIndex(rest, ":"); i >= 0 {
				rest, inner = rest[:i], rest[i+1:]
				if i := strings.LastIndex(rest, ":"); i >= 0 {
					if _, err := netip.ParseAddr(strings.Trim(rest[:i], "[]")); err != nil {
						r.refuse(item, spec.BadValue, v)
						continue
					}
					rest = rest[i+1:]
				}
				outer = rest
			} else {
				inner = rest
			}
		}
		p, ok := r.port(item, inner, protocol)
		if !ok {
			continue
		}
		outside := published{port: p, at: item}
		if outer != "" {
			first, last, ok := span(outer)
			if !ok || last-first != p.Last-p.First && p.Last != p.First {
				r.refuse(item, spec.BadValue, outer)
				continue
			}
			outside.first = first
		}
		outside.detail = inner + "/" + p.Protocol
		s.Ports = append(s.Ports, p)
		r.ports[s.Name] = append(r.ports[s.Name], outside)
	}
}

func (r *reader) port(n *node, v, protocol string) (spec.Port, bool) {
	protocol = strings.ToLower(protocol)
	if protocol == "" {
		protocol = "tcp"
	}
	first, last, ok := span(v)
	if !ok || protocol != "tcp" && protocol != "udp" {
		r.refuse(n, spec.BadValue, v+"/"+protocol)
		return spec.Port{}, false
	}
	return spec.Port{First: first, Last: last, Protocol: protocol}, true
}

func (r *reader) expose(s *spec.Service, n *node) {
	for _, item := range r.items(n) {
		if v, ok := r.word(item); ok {
			inner, protocol, _ := strings.Cut(v, "/")
			if p, ok := r.port(item, inner, protocol); ok {
				s.Ports = append(s.Ports, p)
			}
		}
	}
}

func (r *reader) closed() {
	for _, service := range r.plan.Services {
		for _, p := range r.ports[service.Name] {
			if w := r.plan.Web; w != nil && w.Service == service.Name && p.port.Protocol == "tcp" && p.port.First == w.Port && p.port.Last == w.Port {
				continue
			}
			r.say(spec.Dropped, p.at, spec.PortClosed, p.detail)
		}
	}
}
