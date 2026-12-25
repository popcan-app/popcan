package publicpage

import (
	"slices"
	"strconv"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/token"
)

// follow gives everything v can be, as far as the script says. ok is false when it can be something else too.
func (s *script) follow(v value, depth int) (all []value, ok bool) {
	if !s.spend(1) || depth > maxFollow {
		return nil, false
	}
	depth++
	switch v.kind {
	case isUnknown:
		return nil, false
	case isExpr:
		return s.followExpr(v, depth)
	case isParam:
		given, ok := s.given(v.fn, v.at, depth)
		return s.each(given, ok, depth)
	case isMember:
		of, ok := s.follow(*v.of, depth)
		for _, o := range of {
			parts, known := s.partOf(o, v.text, depth)
			parts, known = s.each(parts, known, depth)
			all, ok = append(all, parts...), ok && known
		}
		return all, ok
	case isDefault:
		all, ok := s.follow(*v.of, depth)
		more, known := s.follow(*v.or, depth)
		return append(all, more...), ok && known
	case isElement:
		lists, ok := s.follow(*v.of, depth)
		for _, l := range lists {
			a, is := l.e.(*ast.ArrayLiteral)
			if l.kind != isArray || !is {
				ok = false
				continue
			}
			for _, e := range a.Value {
				item := expr(e, l.in)
				if sp, spread := e.(*ast.SpreadElement); spread {
					list := expr(sp.Expression, l.in)
					item = value{kind: isElement, of: &list}
				}
				parts, known := s.follow(item, depth)
				all, ok = append(all, parts...), ok && known
			}
		}
		return all, ok
	}
	return []value{v}, true
}

func (s *script) each(in []value, ok bool, depth int) (all []value, known bool) {
	for _, v := range in {
		parts, is := s.follow(v, depth)
		all, ok = append(all, parts...), ok && is
	}
	return all, ok
}

func (s *script) followExpr(v value, depth int) ([]value, bool) {
	nothing := []value{{kind: isNothing}}
	either := func(e ...ast.Expression) ([]value, bool) {
		var in []value
		for _, x := range e {
			in = append(in, expr(x, v.in))
		}
		return s.each(in, true, depth)
	}
	switch t := unwrap(v.e).(type) {
	case nil:
		return nothing, true
	case *ast.StringLiteral:
		return []value{{kind: isText, text: t.Value.String()}}, true
	case *ast.NumberLiteral:
		return []value{{kind: isText, text: t.Literal}}, true
	case *ast.BooleanLiteral, *ast.NullLiteral, *ast.RegExpLiteral:
		return nothing, true
	case *ast.TemplateLiteral:
		if t.Tag != nil {
			return nil, false
		}
		texts, ok := []string{""}, true
		for i, e := range t.Elements {
			texts = s.combined(texts, []string{e.Parsed.String()})
			if i < len(t.Expressions) {
				more, known := s.strings(expr(t.Expressions[i], v.in), depth)
				texts, ok = s.combined(texts, more), ok && known
			}
		}
		return textsOf(texts, ok)
	case *ast.BinaryExpression:
		switch t.Operator {
		case token.PLUS:
			left, ok := s.strings(expr(t.Left, v.in), depth)
			right, known := s.strings(expr(t.Right, v.in), depth)
			return textsOf(s.combined(left, right), ok && known)
		case token.LOGICAL_AND:
			all, ok := either(t.Right)
			return append(all, nothing...), ok
		case token.LOGICAL_OR, token.COALESCE:
			return either(t.Left, t.Right)
		}
		return nothing, true
	case *ast.ConditionalExpression:
		return either(t.Consequent, t.Alternate)
	case *ast.SequenceExpression:
		return either(t.Sequence[len(t.Sequence)-1])
	case *ast.AssignExpression:
		return either(t.Right)
	case *ast.UnaryExpression:
		return nothing, true
	case *ast.ObjectLiteral:
		return []value{{kind: isObject, e: t, in: v.in}}, true
	case *ast.ArrayLiteral:
		return []value{{kind: isArray, e: t, in: v.in}}, true
	case *ast.FunctionLiteral, *ast.ArrowFunctionLiteral, *ast.ClassLiteral:
		return []value{{kind: isFunction, e: t, in: v.in}}, true
	case *ast.DotExpression:
		return s.follow(member(expr(t.Left, v.in), t.Identifier.Name.String()), depth)
	case *ast.BracketExpression:
		keys, ok := s.strings(expr(t.Member, v.in), depth)
		var in []value
		for _, k := range keys {
			in = append(in, member(expr(t.Left, v.in), k))
		}
		return s.each(in, ok, depth)
	case *ast.CallExpression:
		return s.followCall(t, v.in, depth)
	case *ast.Identifier:
		n := t.Name.String()
		b := v.in.find(n)
		if b == nil {
			return nothing, n == "undefined"
		}
		return s.each(b.from, len(b.from) > 0 && !b.changed, depth)
	}
	return nil, false
}

// followCall sees through Object.freeze and through what wraps a component, such as memo and forwardRef.
func (s *script) followCall(c *ast.CallExpression, in *scope, depth int) ([]value, bool) {
	if len(c.ArgumentList) == 0 || len(c.ArgumentList) > 2 {
		return nil, false
	}
	first, ok := s.follow(expr(c.ArgumentList[0], in), depth)
	if of, name := memberOf(c.Callee); of != nil && name == "freeze" {
		return first, ok
	}
	if ok && len(first) == 1 && first[0].kind == isFunction && !hasProps(c) {
		return first, true
	}
	return nil, false
}

// hasProps tells a call that makes an element, given what the component gets, from one that wraps the component.
func hasProps(c *ast.CallExpression) bool {
	if len(c.ArgumentList) < 2 {
		return false
	}
	switch c.ArgumentList[1].(type) {
	case *ast.FunctionLiteral, *ast.ArrowFunctionLiteral:
		return false
	}
	return true
}

// given is what every caller of f gives it as its parameter at.
func (s *script) given(f *function, at, depth int) ([]value, bool) {
	switch {
	case f.list != nil && at == 0:
		return []value{{kind: isElement, of: f.list}}, true
	case f.list != nil && at == 1:
		return []value{{kind: isNothing}}, true
	case f.held == "":
		return nil, false
	}
	return s.givenTo(f.held, f.in.up, at, depth)
}

func spreads(in []ast.Expression) bool {
	return slices.ContainsFunc(in, func(e ast.Expression) bool {
		_, spread := e.(*ast.SpreadElement)
		return spread
	})
}

func (s *script) givenTo(held string, in *scope, at, depth int) ([]value, bool) {
	b := in.find(held)
	if b == nil || b.changed || depth > maxFollow || !s.spend(len(b.uses)) {
		return nil, false
	}
	var all []value
	ok := true
	for _, u := range b.uses {
		switch {
		case u.call != nil && u.at == -1:
			args := u.call.ArgumentList
			switch {
			case spreads(args):
				ok = false
			case at < len(args):
				all = append(all, expr(args[at], u.in))
			default:
				all = append(all, value{kind: isNothing})
			}
		case u.call != nil && u.at == 0 && hasProps(u.call):
			if at == 0 {
				all = append(all, expr(u.call.ArgumentList[1], u.in))
			} else {
				ok = false
			}
		case u.at == 0 && u.into != "":
			more, known := s.givenTo(u.into, u.in, at, depth+1)
			all, ok = append(all, more...), ok && known
		default:
			ok = false
		}
	}
	return all, ok
}

// partOf is what the member key of one value is.
func (s *script) partOf(o value, key string, depth int) (now []value, ok bool) {
	absent := []value{{kind: isAbsent}}
	switch o.kind {
	case isNothing, isAbsent, isText:
		return absent, true
	case isRest:
		if slices.Contains(o.not, key) {
			return absent, true
		}
		of, ok := s.follow(*o.of, depth)
		for _, v := range of {
			parts, known := s.partOf(v, key, depth+1)
			now, ok = append(now, parts...), ok && known
		}
		return now, ok
	case isArray:
		a := o.e.(*ast.ArrayLiteral)
		i, err := strconv.Atoi(key)
		if err != nil || i < 0 || i >= len(a.Value) || spreads(a.Value[:i+1]) {
			return nil, false
		}
		return []value{expr(a.Value[i], o.in)}, true
	case isObject:
	default:
		return nil, false
	}
	props := o.e.(*ast.ObjectLiteral).Value
	if !s.spend(len(props)) {
		return nil, false
	}
	now, ok = absent, true
	for _, p := range props {
		switch p := p.(type) {
		case *ast.PropertyShort:
			if p.Name.Name.String() == key {
				now, ok = []value{expr(&p.Name, o.in)}, true
			}
		case *ast.PropertyKeyed:
			name, known := keyOf(p)
			switch {
			case !known:
				names, all := s.strings(expr(p.Key, o.in), depth)
				if !all || slices.Contains(names, key) {
					now = append(slices.Clone(now), expr(p.Value, o.in))
				}
			case name == key:
				now, ok = []value{expr(p.Value, o.in)}, p.Kind == ast.PropertyKindValue
			}
		case *ast.SpreadElement:
			of, known := s.follow(expr(p.Expression, o.in), depth)
			ok = ok && known
			var more []value
			kept := len(of) == 0
			for _, v := range of {
				parts, known := s.partOf(v, key, depth+1)
				ok = ok && known
				for _, part := range parts {
					if part.kind == isAbsent {
						kept = true
					} else {
						more = append(more, part)
					}
				}
			}
			if kept {
				more = append(more, now...)
			}
			now = more
		}
	}
	return now, ok
}

func (s *script) strings(v value, depth int) ([]string, bool) {
	all, ok := s.follow(v, depth)
	var out []string
	for _, v := range all {
		if !slices.Contains(out, v.text) && len(out) < maxTexts {
			out = append(out, v.text)
		}
	}
	return out, ok && len(out) < maxTexts
}

func (s *script) combined(a, b []string) []string {
	var out []string
	if !s.spend(len(a) * len(b) / 8) {
		return nil
	}
	for _, x := range a {
		for _, y := range b {
			if len(out) < maxTexts && len(x)+len(y) < 200 {
				out = append(out, x+y)
			}
		}
	}
	return out
}

func textsOf(texts []string, ok bool) ([]value, bool) {
	out := make([]value, 0, len(texts))
	for _, t := range texts {
		out = append(out, value{kind: isText, text: t})
	}
	return out, ok && len(texts) > 0 && len(texts) < maxTexts
}

func (s *script) prop(props value, key string) (texts []string, ok bool) {
	s.work = 0
	return s.strings(member(props, key), 0)
}

func (s *script) autofill(k kinds, props value) bool {
	all, ok := s.prop(props, "autoComplete")
	lower, _ := s.prop(props, "autocomplete")
	for _, t := range append(all, lower...) {
		k.token(t)
	}
	return ok
}

// makers are what the script makes elements with: whatever is called with the name of a tag and an object.
func (s *script) makers() map[*name]bool {
	out := map[*name]bool{}
	for _, c := range s.calls {
		if len(c.ArgumentList) < 2 {
			continue
		}
		id, called := c.Callee.(*ast.Identifier)
		_, tag := c.ArgumentList[0].(*ast.StringLiteral)
		_, props := c.ArgumentList[1].(*ast.ObjectLiteral)
		if called && tag && props {
			if b := c.in.find(id.Name.String()); b != nil {
				out[b] = true
			}
		}
	}
	return out
}

func (s *script) makes(c call, makers map[*name]bool) bool {
	if id, ok := c.Callee.(*ast.Identifier); ok {
		return makers[c.in.find(id.Name.String())]
	}
	callee := c.Callee
	if t, ok := callee.(*ast.SequenceExpression); ok {
		callee = t.Sequence[len(t.Sequence)-1]
	}
	_, name := memberOf(callee)
	return name == "createElement" || name == "jsx" || name == "jsxs"
}

// fields finds the fields of a page for a password or a card.
func (s *script) fields(k kinds) {
	for _, t := range s.texts {
		k.token(t)
		if secretText.MatchString(t) {
			k[SecretPassword] = true
		}
	}
	for _, o := range s.objects {
		for _, p := range o.Value {
			if kp, ok := p.(*ast.PropertyKeyed); ok {
				if key, ok := keyOf(kp); ok && key == "type" {
					s.work = 0
					texts, _ := s.strings(expr(kp.Value, o.in), 0)
					k[SecretPassword] = k[SecretPassword] || isPassword(texts)
				}
			}
		}
	}
	for _, a := range s.sets {
		if a.left.Identifier.Name.String() != "type" {
			continue
		}
		s.work = 0
		texts, ok := s.strings(a.right, 0)
		_, of := memberOf(a.left.Left)
		k[SecretPassword] = k[SecretPassword] || isPassword(texts) || !ok && of == "current"
	}
	makers := s.makers()
	for _, c := range s.calls {
		s.field(k, c, makers)
	}
}

func (s *script) field(k kinds, c call, makers map[*name]bool) {
	args := c.ArgumentList
	if _, name := memberOf(c.Callee); name == "setAttribute" && len(args) == 2 {
		s.work = 0
		if names, _ := s.strings(expr(args[0], c.in), 0); slices.Contains(names, "type") {
			s.work = 0
			texts, ok := s.strings(expr(args[1], c.in), 0)
			k[SecretPassword] = k[SecretPassword] || isPassword(texts) || !ok
		}
	}
	if len(args) < 2 || !hasProps(c.CallExpression) || !s.makes(c, makers) {
		return
	}
	s.work = 0
	tags, known := s.follow(expr(args[0], c.in), 0)
	is := func(names ...string) bool {
		return slices.ContainsFunc(tags, func(v value) bool {
			return v.kind == isText && slices.Contains(names, strings.ToLower(v.text))
		})
	}
	props := expr(args[1], c.in)
	if input := is("input"); input || !known {
		texts, ok := s.prop(props, "type")
		k[SecretPassword] = k[SecretPassword] || isPassword(texts) || !ok
	}
	if !known || is("input", "select", "textarea") {
		k[SecretCard] = k[SecretCard] || !s.autofill(k, props)
	}
}
