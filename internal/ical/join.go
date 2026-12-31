package ical

import (
	"slices"
	"strconv"
	"strings"

	"github.com/popcan-app/popcan/internal/contentline"
)

// Join puts objects into one file. Two zones that have one name but other clocks get two names.
type Join struct {
	head   []string
	begun  bool
	zones  map[string]string
	blocks strings.Builder
	body   strings.Builder
}

func (j *Join) Add(o *Object) {
	var head []string
	for _, p := range o.root.parts {
		if p.sub == nil {
			head = append(head, p.prop.Raw())
		}
	}
	if !j.begun {
		j.begun, j.head, j.zones = true, head, map[string]string{}
	} else {
		j.head = slices.DeleteFunc(j.head, func(l string) bool { return !slices.Contains(head, l) })
	}
	names := map[string]string{}
	for _, z := range o.root.subs(zone) {
		id, text := z.value("TZID"), z.text()
		name := id
		for n := 2; ; n++ {
			had, ok := j.zones[name]
			if !ok {
				j.zones[name] = text
				z = z.clone()
				renameZone(z, map[string]string{id: name})
				if p, _ := z.get("TZID"); name != id {
					z.put(p.With(name, nil))
				}
				z.write(&j.blocks)
				break
			}
			if had == text || o.clock.zone(id) != nil {
				break
			}
			name = id + " " + strconv.Itoa(n)
		}
		if name != id {
			names[id] = name
		}
	}
	for _, p := range o.root.parts {
		if p.sub == nil || p.sub.name == zone {
			continue
		}
		c := p.sub
		if len(names) > 0 {
			c = c.clone()
			renameZone(c, names)
		}
		c.write(&j.body)
	}
}

func renameZone(c *component, names map[string]string) {
	c.walk(func(x *component) {
		for i, p := range x.parts {
			if p.sub != nil {
				continue
			}
			if to, ok := names[p.prop.Param("TZID")]; ok && to != p.prop.Param("TZID") {
				x.parts[i].prop = p.prop.With(p.prop.Value, []string{"TZID"}, "TZID="+contentline.Quote(to))
			}
		}
	})
}

// Bytes is the file, called name unless all objects come from one with a name.
func (j *Join) Bytes(name string) []byte {
	if !j.begun {
		return Encode(Calendar{Name: name}, nil)
	}
	head := j.head
	have := func(prop string) bool {
		return slices.ContainsFunc(head, func(l string) bool { return strings.HasPrefix(strings.ToUpper(l), prop+":") })
	}
	for _, p := range []struct{ name, value string }{{"X-WR-CALNAME", contentline.Escape(name)}, {"PRODID", maker}, {"VERSION", "2.0"}} {
		if !have(p.name) {
			head = slices.Insert(head, 0, contentline.NewProp(p.name, p.value).Raw())
		}
	}
	return []byte("BEGIN:VCALENDAR\r\n" + strings.Join(head, "") + j.blocks.String() + j.body.String() + "END:VCALENDAR\r\n")
}
