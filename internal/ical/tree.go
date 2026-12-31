package ical

import (
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/contentline"
)

const maxDepth = 8

type part struct {
	prop contentline.Prop
	sub  *component
}

// component is a block of a file. Its parts are in the order they were written in.
type component struct {
	name       string
	begin, end string
	parts      []part
	unfinished bool
}

func newComponent(name string) *component {
	return &component{name: name, begin: "BEGIN:" + name + "\r\n", end: "END:" + name + "\r\n"}
}

// tree gives a component without a name that holds what stands at the top.
func tree(props []contentline.Prop) (*component, error) {
	root := &component{}
	stack := []*component{root}
	events := 0
	for _, p := range props {
		top := stack[len(stack)-1]
		name := p.Name
		if p.Group != "" {
			name = ""
		}
		switch name {
		case "BEGIN":
			c := newComponent(strings.ToUpper(strings.TrimSpace(p.Value)))
			c.begin, c.unfinished = p.Raw(), true
			if len(stack) > maxDepth {
				return nil, ErrTooLarge
			}
			if c.name == event {
				if events++; events > MaxEvents {
					return nil, ErrTooLarge
				}
			}
			top.parts = append(top.parts, part{sub: c})
			stack = append(stack, c)
		case "END":
			name := strings.ToUpper(strings.TrimSpace(p.Value))
			for i := len(stack) - 1; i > 0; i-- {
				if stack[i].name == name {
					stack[i].end, stack[i].unfinished = p.Raw(), false
					stack = stack[:i]
					break
				}
			}
		default:
			top.parts = append(top.parts, part{prop: p})
		}
	}
	return root, nil
}

func (c *component) write(b *strings.Builder) {
	b.WriteString(c.begin)
	for _, p := range c.parts {
		if p.sub != nil {
			p.sub.write(b)
		} else {
			b.WriteString(p.prop.Raw())
		}
	}
	b.WriteString(c.end)
}

func (c *component) text() string {
	var b strings.Builder
	c.write(&b)
	return b.String()
}

func (c *component) index(name string) int {
	return slices.IndexFunc(c.parts, func(p part) bool { return p.sub == nil && p.prop.Name == name })
}

func (c *component) get(name string) (contentline.Prop, bool) {
	if i := c.index(name); i >= 0 {
		return c.parts[i].prop, true
	}
	return contentline.Prop{}, false
}

func (c *component) value(name string) string {
	p, _ := c.get(name)
	return p.Value
}

func (c *component) drop(names ...string) {
	c.parts = slices.DeleteFunc(c.parts, func(p part) bool { return p.sub == nil && slices.Contains(names, p.prop.Name) })
}

// put replaces the first property of that name, or adds it behind the last of those in after, else behind all properties.
func (c *component) put(p contentline.Prop, after ...string) {
	if i := c.index(p.Name); i >= 0 {
		c.parts[i].prop = p
		return
	}
	c.add(p, after...)
}

func (c *component) add(p contentline.Prop, after ...string) {
	at := 0
	for i, x := range c.parts {
		if x.sub == nil && (len(after) == 0 || slices.Contains(after, x.prop.Name)) {
			at = i + 1
		}
	}
	if at == 0 && len(after) > 0 {
		c.add(p)
		return
	}
	c.parts = slices.Insert(c.parts, at, part{prop: p})
}

func (c *component) subs(name string) []*component {
	var out []*component
	for _, p := range c.parts {
		if p.sub != nil && p.sub.name == name {
			out = append(out, p.sub)
		}
	}
	return out
}

// walk visits a component and all inside it.
func (c *component) walk(f func(*component)) {
	f(c)
	for _, p := range c.parts {
		if p.sub != nil {
			p.sub.walk(f)
		}
	}
}

func (c *component) clone() *component {
	out := *c
	out.parts = slices.Clone(c.parts)
	for i, p := range out.parts {
		if p.sub != nil {
			out.parts[i].sub = p.sub.clone()
		}
	}
	return &out
}
