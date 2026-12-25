package publicpage

import (
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
	"github.com/dop251/goja/token"
)

const (
	maxFollow = 60
	maxWork   = 20_000
	maxTexts  = 64
	// maxDepth keeps a script of one endless sum from filling the stack, which would end the server.
	maxDepth = 5000
	maxTotal = 2_000_000
)

type valueKind int

const (
	isUnknown valueKind = iota
	isExpr
	isParam
	isMember
	isRest
	isDefault
	isElement
	isNothing
	isAbsent
	isText
	isObject
	isArray
	isFunction
)

// value is something in a script that is looked at without running it.
type value struct {
	kind valueKind
	e    ast.Expression
	in   *scope
	of   *value
	or   *value
	text string
	not  []string
	fn   *function
	at   int
}

type scope struct {
	up    *scope
	names map[string]*name
	fn    bool
}

func (s *scope) find(n string) *name {
	for ; s != nil; s = s.up {
		if b := s.names[n]; b != nil {
			return b
		}
	}
	return nil
}

func (s *scope) declare(n string, v value) {
	b := s.names[n]
	if b == nil {
		b = &name{}
		s.names[n] = b
	}
	b.from = append(b.from, v)
}

func (s *scope) function() *scope {
	for ; !s.fn; s = s.up {
	}
	return s
}

type name struct {
	from    []value
	changed bool
	uses    []use
}

// use is where a script names something: as what a call calls (at -1), as an argument of it, or elsewhere.
type use struct {
	n    string
	in   *scope
	call *ast.CallExpression
	at   int
	into string
}

type function struct {
	params *ast.ParameterList
	in     *scope
	held   string
	list   *value
}

type call struct {
	*ast.CallExpression
	in *scope
}

type assignment struct {
	left  *ast.DotExpression
	right value
}

// join is one more value a name gets.
type join struct {
	n  string
	in *scope
	v  value
}

type object struct {
	*ast.ObjectLiteral
	in *scope
}

type script struct {
	uses      []use
	calls     []call
	objects   []object
	sets      []assignment
	changed   []use
	joins     []join
	texts     []string
	functions map[ast.Expression]*function
	work      int
	total     int
	depth     int
	deep      bool
}

// spend counts n steps of looking. It is false once a field, or the whole script, took too many.
func (s *script) spend(n int) bool {
	s.work += n
	s.total += n
	return s.work <= maxWork && s.total <= maxTotal
}

// readScript parses what a browser gets. Nothing of it runs.
func readScript(src string) (*script, bool) {
	if len(src) > maxScript {
		return nil, false
	}
	p, err := parser.ParseFile(nil, "", src, parser.IgnoreRegExpErrors, parser.WithDisableSourceMaps)
	if err != nil {
		return nil, false
	}
	s := &script{functions: map[ast.Expression]*function{}}
	top := &scope{names: map[string]*name{}, fn: true}
	for _, st := range p.Body {
		s.walk(st, top)
	}
	if s.deep {
		return nil, false
	}
	for _, u := range s.uses {
		if b := u.in.find(u.n); b != nil {
			b.uses = append(b.uses, u)
		}
	}
	for _, j := range s.joins {
		if b := j.in.find(j.n); b != nil {
			b.from = append(b.from, j.v)
		}
	}
	for _, u := range s.changed {
		if b := u.in.find(u.n); b != nil {
			b.changed = true
		}
	}
	return s, true
}

func inner(in *scope, fn bool) *scope { return &scope{up: in, names: map[string]*name{}, fn: fn} }

func expr(e ast.Expression, in *scope) value {
	if e == nil {
		return value{kind: isNothing}
	}
	return value{kind: isExpr, e: e, in: in}
}

func member(of value, key string) value { return value{kind: isMember, of: &of, text: key} }

func orElse(v value, e ast.Expression, in *scope) value {
	if e == nil {
		return v
	}
	d := expr(e, in)
	return value{kind: isDefault, of: &v, or: &d}
}

// declare gives the names of a pattern what they take of v.
func (s *script) declare(target ast.Expression, v value, names, in *scope) {
	switch t := target.(type) {
	case *ast.Identifier:
		names.declare(t.Name.String(), v)
	case *ast.Binding:
		s.walk(t.Initializer, in)
		s.declare(t.Target, orElse(v, t.Initializer, in), names, in)
	case *ast.AssignExpression:
		s.walk(t.Right, in)
		s.declare(t.Left, orElse(v, t.Right, in), names, in)
	case *ast.ObjectPattern:
		var taken []string
		for _, p := range t.Properties {
			switch p := p.(type) {
			case *ast.PropertyShort:
				n := p.Name.Name.String()
				taken = append(taken, n)
				s.walk(p.Initializer, in)
				names.declare(n, orElse(member(v, n), p.Initializer, in))
			case *ast.PropertyKeyed:
				key, ok := keyOf(p)
				part := value{}
				if ok {
					taken, part = append(taken, key), member(v, key)
				} else {
					s.walk(p.Key, in)
				}
				s.declare(p.Value, part, names, in)
			}
		}
		if t.Rest != nil {
			s.declare(t.Rest, value{kind: isRest, of: &v, not: taken}, names, in)
		}
	case *ast.ArrayPattern:
		for i, e := range t.Elements {
			if e != nil {
				s.declare(e, member(v, strconv.Itoa(i)), names, in)
			}
		}
		if t.Rest != nil {
			s.declare(t.Rest, value{}, names, in)
		}
	}
}

func keyOf(p *ast.PropertyKeyed) (string, bool) {
	switch k := p.Key.(type) {
	case *ast.StringLiteral:
		return k.Value.String(), true
	case *ast.NumberLiteral:
		return k.Literal, true
	case *ast.Identifier:
		return k.Name.String(), !p.Computed
	}
	return "", false
}

func (s *script) bindings(list []*ast.Binding, names, in *scope) {
	for _, b := range list {
		held := ""
		if id, ok := b.Target.(*ast.Identifier); ok {
			held = id.Name.String()
		}
		s.initial(b.Initializer, held, in)
		s.declare(b.Target, expr(b.Initializer, in), names, in)
	}
}

// initial walks what a name is declared as, so that a function is known by the name that holds it.
func (s *script) initial(e ast.Expression, held string, in *scope) {
	switch t := e.(type) {
	case *ast.Identifier:
		s.uses = append(s.uses, use{n: t.Name.String(), in: in, at: 0, into: held})
	case *ast.CallExpression:
		s.call(t, held, in)
	case *ast.FunctionLiteral, *ast.ArrowFunctionLiteral:
		s.function(e, &function{held: held}, in)
	default:
		s.walk(e, in)
	}
}

func (s *script) function(e ast.Expression, f *function, in *scope) {
	f.in = inner(in, true)
	s.functions[e] = f
	var body ast.Node
	switch t := e.(type) {
	case *ast.FunctionLiteral:
		f.params, body = t.ParameterList, t.Body
		if t.Name != nil && f.held == "" {
			f.in.declare(t.Name.Name.String(), value{})
		}
	case *ast.ArrowFunctionLiteral:
		f.params, body = t.ParameterList, t.Body
	}
	if f.params != nil {
		for i, b := range f.params.List {
			s.walk(b.Initializer, f.in)
			s.declare(b.Target, orElse(value{kind: isParam, fn: f, at: i}, b.Initializer, f.in), f.in, f.in)
		}
		if f.params.Rest != nil {
			s.declare(f.params.Rest, value{}, f.in, f.in)
		}
	}
	s.walk(body, f.in)
}

var overLists = []string{"map", "flatMap", "forEach", "filter", "find"}

func (s *script) call(c *ast.CallExpression, held string, in *scope) {
	s.calls = append(s.calls, call{c, in})
	if id, ok := c.Callee.(*ast.Identifier); ok {
		s.uses = append(s.uses, use{n: id.Name.String(), in: in, call: c, at: -1})
	} else {
		s.walk(c.Callee, in)
	}
	for i, a := range c.ArgumentList {
		switch t := a.(type) {
		case *ast.Identifier:
			s.uses = append(s.uses, use{n: t.Name.String(), in: in, call: c, at: i, into: held})
		case *ast.FunctionLiteral, *ast.ArrowFunctionLiteral:
			f := &function{}
			if of, name := memberOf(c.Callee); of != nil && i == 0 && slices.Contains(overLists, name) {
				l := expr(of, in)
				f.list = &l
			} else if i == 0 {
				f.held = held
			}
			s.function(a, f, in)
		default:
			s.walk(a, in)
		}
	}
}

func unwrap(e ast.Expression) ast.Expression {
	for {
		switch t := e.(type) {
		case *ast.OptionalChain:
			e = t.Expression
		case *ast.Optional:
			e = t.Expression
		default:
			return e
		}
	}
}

func memberOf(e ast.Expression) (ast.Expression, string) {
	switch t := unwrap(e).(type) {
	case *ast.DotExpression:
		return t.Left, t.Identifier.Name.String()
	case *ast.BracketExpression:
		if k, ok := t.Member.(*ast.StringLiteral); ok {
			return t.Left, k.Value.String()
		}
	}
	return nil, ""
}

func baseOf(e ast.Expression) *ast.Identifier {
	switch t := unwrap(e).(type) {
	case *ast.DotExpression:
		return baseOf(t.Left)
	case *ast.BracketExpression:
		return baseOf(t.Left)
	case *ast.Identifier:
		return t
	}
	return nil
}

// change notes what an assignment may do to the names in its left side.
func (s *script) change(left ast.Expression, right value, in *scope) {
	switch t := left.(type) {
	case *ast.Identifier:
		s.changed = append(s.changed, use{n: t.Name.String(), in: in})
	case *ast.DotExpression:
		key := t.Identifier.Name.String()
		s.sets = append(s.sets, assignment{t, right})
		if id := baseOf(t); id != nil && (key == "type" || strings.EqualFold(key, "autocomplete")) {
			s.changed = append(s.changed, use{n: id.Name.String(), in: in})
		}
		s.walk(t.Left, in)
	case *ast.BracketExpression:
		if id := baseOf(t); id != nil {
			s.changed = append(s.changed, use{n: id.Name.String(), in: in})
		}
		s.walk(t.Left, in)
		s.walk(t.Member, in)
	default:
		names := inner(nil, true)
		s.declare(left, value{}, names, in)
		for n := range names.names {
			s.changed = append(s.changed, use{n: n, in: in})
		}
	}
}

func (s *script) assign(t *ast.AssignExpression, in *scope) {
	id, plain := t.Left.(*ast.Identifier)
	if !plain || t.Operator != token.ASSIGN {
		s.walk(t.Right, in)
		s.change(t.Left, expr(t.Right, in), in)
		return
	}
	n := id.Name.String()
	s.initial(t.Right, n, in)
	s.joins = append(s.joins, join{n: n, in: in, v: expr(t.Right, in)})
}

var nodeType = reflect.TypeFor[ast.Node]()

// walk goes through every part of a script and notes its names, calls, objects and texts.
func (s *script) walk(n ast.Node, in *scope) {
	if n == nil || reflect.ValueOf(n).IsNil() || s.deep {
		return
	}
	if s.depth++; s.depth > maxDepth {
		s.deep = true
		return
	}
	defer func() { s.depth-- }()
	switch t := n.(type) {
	case *ast.Identifier:
		s.uses = append(s.uses, use{n: t.Name.String(), in: in, at: -2})
	case *ast.StringLiteral:
		s.texts = append(s.texts, t.Value.String())
	case *ast.TemplateLiteral:
		s.walk(t.Tag, in)
		for _, e := range t.Elements {
			s.texts = append(s.texts, e.Parsed.String())
		}
		for _, e := range t.Expressions {
			s.walk(e, in)
		}
	case *ast.DotExpression:
		if _, ok := t.Left.(*ast.Identifier); !ok {
			s.walk(t.Left, in)
		}
	case *ast.CallExpression:
		s.call(t, "", in)
	case *ast.FunctionLiteral, *ast.ArrowFunctionLiteral:
		s.function(n.(ast.Expression), &function{}, in)
	case *ast.FunctionDeclaration:
		f := &function{}
		if t.Function.Name != nil {
			f.held = t.Function.Name.Name.String()
			in.declare(f.held, expr(t.Function, in))
		}
		s.function(t.Function, f, in)
	case *ast.ClassDeclaration:
		if t.Class.Name != nil {
			in.declare(t.Class.Name.Name.String(), expr(t.Class, in))
		}
		s.walk(t.Class, in)
	case *ast.ClassLiteral:
		s.walk(t.SuperClass, in)
		for _, e := range t.Body {
			s.walk(e, in)
		}
	case *ast.MethodDefinition:
		s.walk(t.Body, in)
	case *ast.FieldDefinition:
		s.walk(t.Initializer, in)
	case *ast.ObjectLiteral:
		s.objects = append(s.objects, object{t, in})
		for _, p := range t.Value {
			s.walk(p, in)
		}
	case *ast.PropertyShort:
		s.walk(&t.Name, in)
	case *ast.PropertyKeyed:
		if t.Computed {
			s.walk(t.Key, in)
		}
		s.walk(t.Value, in)
	case *ast.AssignExpression:
		s.assign(t, in)
	case *ast.UnaryExpression:
		if t.Operator == token.INCREMENT || t.Operator == token.DECREMENT || t.Operator == token.DELETE {
			s.change(t.Operand, value{kind: isNothing}, in)
			return
		}
		s.walk(t.Operand, in)
	case *ast.VariableStatement:
		s.bindings(t.List, in.function(), in)
	case *ast.LexicalDeclaration:
		s.bindings(t.List, in, in)
	case *ast.BlockStatement:
		b := inner(in, false)
		for _, st := range t.List {
			s.walk(st, b)
		}
	case *ast.ForStatement:
		f := inner(in, false)
		switch i := t.Initializer.(type) {
		case *ast.ForLoopInitializerExpression:
			s.walk(i.Expression, f)
		case *ast.ForLoopInitializerVarDeclList:
			s.bindings(i.List, in.function(), f)
		case *ast.ForLoopInitializerLexicalDecl:
			s.bindings(i.LexicalDeclaration.List, f, f)
		}
		s.walk(t.Test, f)
		s.walk(t.Update, f)
		s.walk(t.Body, f)
	case *ast.ForOfStatement:
		l := expr(t.Source, in)
		s.loop(t.Into, value{kind: isElement, of: &l}, t.Source, t.Body, in)
	case *ast.ForInStatement:
		s.loop(t.Into, value{}, t.Source, t.Body, in)
	case *ast.SwitchStatement:
		s.walk(t.Discriminant, in)
		b := inner(in, false)
		for _, c := range t.Body {
			s.walk(c.Test, b)
			for _, st := range c.Consequent {
				s.walk(st, b)
			}
		}
	case *ast.TryStatement:
		s.walk(t.Body, in)
		s.walk(t.Finally, in)
		if t.Catch != nil {
			c := inner(in, false)
			if t.Catch.Parameter != nil {
				s.declare(t.Catch.Parameter, value{}, c, c)
			}
			s.walk(t.Catch.Body, c)
		}
	case *ast.LabelledStatement:
		s.walk(t.Statement, in)
	case *ast.BranchStatement, *ast.MetaProperty:
	default:
		s.parts(n, in)
	}
}

func (s *script) loop(into ast.ForInto, v value, source ast.Expression, body ast.Statement, in *scope) {
	f := inner(in, false)
	switch i := into.(type) {
	case *ast.ForIntoVar:
		s.declare(i.Binding.Target, v, in.function(), f)
	case *ast.ForDeclaration:
		s.declare(i.Target, v, f, f)
	case *ast.ForIntoExpression:
		s.change(i.Expression, value{}, f)
	}
	s.walk(source, f)
	s.walk(body, f)
}

func (s *script) parts(n ast.Node, in *scope) {
	v := reflect.Indirect(reflect.ValueOf(n))
	if v.Kind() != reflect.Struct {
		return
	}
	for _, f := range v.Fields() {
		if f.Kind() == reflect.Slice {
			for j := range f.Len() {
				s.part(f.Index(j), in)
			}
			continue
		}
		s.part(f, in)
	}
}

func (s *script) part(f reflect.Value, in *scope) {
	if (f.Kind() == reflect.Interface || f.Kind() == reflect.Pointer) && !f.IsNil() && f.Type().Implements(nodeType) {
		s.walk(f.Interface().(ast.Node), in)
	}
}
