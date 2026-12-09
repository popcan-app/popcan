package scripthost

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/file"
	"github.com/dop251/goja/parser"

	"github.com/popcan-app/popcan/internal/agenttools/fetch"
)

type LintFn struct {
	Name    string   `json:"name"`
	Needs   []string `json:"needs"`
	Mutates bool     `json:"mutates"`
}

type LintHost struct {
	Need    string `json:"need,omitempty"`
	Mutates bool   `json:"mutates,omitempty"`
}

type LintPackage struct {
	Arg  int    `json:"arg"`
	Need string `json:"need"`
}

// LintSpec is what Analyze checks the code against: the described functions, the host
// modules' needs, the allowed hosts, which arguments name a host or a package, which
// modules give secrets, where secrets must not go and which modules act on a screen.
type LintSpec struct {
	Functions []LintFn                       `json:"functions"`
	Modules   map[string]map[string]LintHost `json:"modules"`
	Hosts     []string                       `json:"hosts"`
	HostArgs  map[string]int                 `json:"hostArgs"`
	Packages  map[string]LintPackage         `json:"packages"`
	Sources   []string                       `json:"sources"`
	Sinks     []string                       `json:"sinks"`
	Actions   []string                       `json:"actions"`
	Strict    []string                       `json:"strict,omitempty"`
}

var credentialName = regexp.MustCompile(`(?i)^(password|passwd|passcode|pin|otp|secret|client_?secret|token|access_?token|refresh_?token|id_?token|auth_?token|api_?key|cookie|set-cookie|authorization)$`)

func Granted(granted []string, need string) bool {
	return Env{Granted: granted}.granted(need)
}

func (h *Host) Analyze(ctx context.Context, files Files, spec LintSpec) ([]Problem, error) {
	var out []Problem
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if ctx.Err() != nil {
			return nil, ErrTimeout
		}
		if !checkFile(name) || !Lintable(name, files[name]) {
			continue
		}
		js, _, err := h.compiler.compile(name, files[name])
		if err != nil {
			return nil, err
		}
		found, err := analyzeFile(name, js, spec)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	return SortProblems(out), nil
}

type callee struct {
	mod, name string
	local     bool
}

func (c callee) full() string {
	if c.mod == "" {
		return c.name
	}
	return c.mod + "." + c.name
}

type analyzer struct {
	name    string
	prog    *ast.Program
	spec    LintSpec
	budget  int
	popcan  map[string]bool
	helpers map[string]ast.Node
	fns     map[string]ast.Node
	tainted map[string]bool
	objects map[string]bool
	seen    map[string]bool
	out     []Problem
}

func analyzeFile(name, js string, spec LintSpec) ([]Problem, error) {
	prog, err := parser.ParseFile(nil, name, js, 0)
	if err != nil {
		return nil, &CompileError{File: name, Messages: []string{ProblemMessage(err.Error())}}
	}
	a := &analyzer{
		name: name, prog: prog, spec: spec, budget: 4 * maxCheckNodes,
		popcan: map[string]bool{}, helpers: map[string]ast.Node{}, fns: map[string]ast.Node{}, tainted: map[string]bool{}, objects: map[string]bool{}, seen: map[string]bool{},
	}
	a.collect()
	if !a.forbidden() || !a.taint() {
		return nil, ErrTooLarge
	}
	for _, f := range spec.Functions {
		impl, ok := a.fns[f.Name]
		if !ok {
			continue
		}
		if !a.function(f, impl) {
			return nil, ErrTooLarge
		}
	}
	return a.out, nil
}

var fileType = reflect.TypeFor[*file.File]()

func (a *analyzer) inspect(root any, f func(ast.Node) bool) bool {
	var walk func(v reflect.Value) bool
	walk = func(v reflect.Value) bool {
		a.budget--
		if a.budget < 0 {
			return false
		}
		switch v.Kind() {
		case reflect.Interface:
			if v.IsNil() {
				return true
			}
			return walk(v.Elem())
		case reflect.Pointer:
			if v.IsNil() || v.Type() == fileType {
				return true
			}
			if n, ok := reflect.TypeAssert[ast.Node](v); ok && !f(n) {
				return true
			}
			return walk(v.Elem())
		case reflect.Struct:
			for i := range v.NumField() {
				if v.Type().Field(i).IsExported() && !walk(v.Field(i)) {
					return false
				}
			}
		case reflect.Slice:
			for i := range v.Len() {
				if !walk(v.Index(i)) {
					return false
				}
			}
		}
		return true
	}
	return walk(reflect.ValueOf(root))
}

func (a *analyzer) report(n ast.Node, severity, msg string) {
	line, col := 1, 1
	if a.prog.File != nil {
		p := a.prog.File.Position(int(n.Idx0()))
		line, col = max(p.Line, 1), max(p.Column, 1)
	}
	p := Problem{File: a.name, Line: line, Column: col, Severity: severity, Message: ProblemMessage(msg)}
	key := fmt.Sprintf("%d:%d:%s", p.Line, p.Column, p.Message)
	if a.seen[key] || len(a.out) >= MaxProblems {
		return
	}
	a.seen[key] = true
	a.out = append(a.out, p)
}

func isModule(spec LintSpec, name string) bool {
	_, ok := spec.Modules[name]
	return ok
}

func (a *analyzer) callee(e ast.Expression) callee {
	if s, ok := e.(*ast.SequenceExpression); ok && len(s.Sequence) > 0 {
		e = s.Sequence[len(s.Sequence)-1]
	}
	switch c := e.(type) {
	case *ast.Identifier:
		n := c.Name.String()
		return callee{name: n, local: true}
	case *ast.DotExpression:
		prop := c.Identifier.Name.String()
		switch l := c.Left.(type) {
		case *ast.Identifier:
			ln := l.Name.String()
			switch {
			case a.popcan[ln]:
				return callee{name: prop}
			case ln == "checkpoint" && prop == "soft":
				return callee{name: "checkpoint.soft"}
			case isModule(a.spec, ln):
				return callee{mod: ln, name: prop}
			}
		case *ast.DotExpression:
			if li, ok := l.Left.(*ast.Identifier); ok && a.popcan[li.Name.String()] {
				mod := l.Identifier.Name.String()
				if mod == "checkpoint" && prop == "soft" {
					return callee{name: "checkpoint.soft"}
				}
				return callee{mod: mod, name: prop}
			}
		}
	}
	return callee{}
}

func isFunc(e ast.Node) bool {
	switch e.(type) {
	case *ast.FunctionLiteral, *ast.ArrowFunctionLiteral:
		return true
	}
	return false
}

func firstArg(args []ast.Expression) ast.Expression {
	if len(args) == 0 {
		return nil
	}
	return args[0]
}

func stringArg(args []ast.Expression, i int) (string, bool) {
	if i >= len(args) {
		return "", false
	}
	switch v := args[i].(type) {
	case *ast.StringLiteral:
		return v.Value.String(), true
	case *ast.TemplateLiteral:
		if len(v.Elements) > 0 {
			if len(v.Expressions) == 0 {
				return v.Elements[0].Parsed.String(), true
			}
			return v.Elements[0].Parsed.String(), false
		}
	}
	return "", false
}

func (a *analyzer) collect() {
	bind := func(name string, init ast.Expression) {
		switch v := init.(type) {
		case *ast.CallExpression:
			if id, ok := v.Callee.(*ast.Identifier); ok && id.Name.String() == "require" {
				if s, ok := stringArg(v.ArgumentList, 0); ok && (s == "popcan" || strings.HasPrefix(s, "popcan/")) {
					a.popcan[name] = true
				}
				return
			}
			if c := a.callee(v.Callee); !c.local && c.mod == "" && c.name == "fn" && len(v.ArgumentList) > 1 {
				a.fns[name] = v.ArgumentList[1]
			}
		case *ast.FunctionLiteral, *ast.ArrowFunctionLiteral:
			a.helpers[name] = v
		}
	}
	for _, st := range a.prog.Body {
		var list []*ast.Binding
		switch s := st.(type) {
		case *ast.VariableStatement:
			list = s.List
		case *ast.LexicalDeclaration:
			list = s.List
		case *ast.FunctionDeclaration:
			if s.Function != nil && s.Function.Name != nil {
				a.helpers[s.Function.Name.Name.String()] = s.Function
			}
		}
		for _, b := range list {
			if id, ok := b.Target.(*ast.Identifier); ok && b.Initializer != nil {
				bind(id.Name.String(), b.Initializer)
			}
		}
	}
	for name, impl := range a.fns {
		if id, ok := impl.(*ast.Identifier); ok {
			if h, ok := a.helpers[id.Name.String()]; ok {
				a.fns[name] = h
			}
		}
	}
}

func (a *analyzer) forbidden() bool {
	return a.inspect(a.prog, func(n ast.Node) bool {
		var callee ast.Expression
		var args []ast.Expression
		switch c := n.(type) {
		case *ast.CallExpression:
			callee, args = c.Callee, c.ArgumentList
		case *ast.NewExpression:
			callee, args = c.Callee, c.ArgumentList
		default:
			return true
		}
		id, ok := callee.(*ast.Identifier)
		if !ok {
			return true
		}
		switch id.Name.String() {
		case "eval", "Function":
			a.report(n, SeverityError, id.Name.String()+" runs code built at run time; skills may not use it")
		case "require":
			if _, lit := firstArg(args).(*ast.StringLiteral); !lit {
				a.report(n, SeverityError, "require with a computed name; import modules by name")
			}
		}
		return true
	})
}

func bindingNames(t ast.Node, out map[string]bool) {
	switch v := t.(type) {
	case *ast.Identifier:
		out[v.Name.String()] = true
	case *ast.ObjectPattern:
		for _, p := range v.Properties {
			switch pp := p.(type) {
			case *ast.PropertyShort:
				out[pp.Name.Name.String()] = true
			case *ast.PropertyKeyed:
				bindingNames(pp.Value, out)
			}
		}
		if v.Rest != nil {
			bindingNames(v.Rest, out)
		}
	case *ast.ArrayPattern:
		for _, e := range v.Elements {
			if e != nil {
				bindingNames(e, out)
			}
		}
		if v.Rest != nil {
			bindingNames(v.Rest, out)
		}
	case *ast.AssignExpression:
		bindingNames(v.Left, out)
	}
}

func secretProp(name string) bool {
	switch name {
	case "code", "link", "url", "value":
		return true
	}
	return credentialName.MatchString(name)
}

func unwrapAwait(e ast.Expression) ast.Expression {
	for {
		w, ok := e.(*ast.AwaitExpression)
		if !ok {
			return e
		}
		e = w.Argument
	}
}

func (a *analyzer) sourceObject(e ast.Expression) bool {
	switch v := unwrapAwait(e).(type) {
	case *ast.CallExpression:
		c := a.callee(v.Callee)
		return c.mod != "" && slices.Contains(a.spec.Sources, c.mod)
	case *ast.Identifier:
		return a.objects[v.Name.String()]
	}
	return false
}

func (a *analyzer) bindSecret(target ast.Node, init ast.Expression) {
	if !a.sourceObject(init) {
		if a.secret(init) {
			bindingNames(target, a.tainted)
		}
		return
	}
	switch t := target.(type) {
	case *ast.Identifier:
		a.objects[t.Name.String()] = true
	case *ast.ObjectPattern:
		for _, p := range t.Properties {
			switch pp := p.(type) {
			case *ast.PropertyShort:
				if secretProp(pp.Name.Name.String()) {
					a.tainted[pp.Name.Name.String()] = true
				}
			case *ast.PropertyKeyed:
				if k, ok := pp.Key.(*ast.StringLiteral); ok && !secretProp(k.Value.String()) {
					continue
				}
				bindingNames(pp.Value, a.tainted)
			}
		}
	default:
		bindingNames(target, a.tainted)
	}
}

func (a *analyzer) secret(e ast.Node) bool {
	if e == nil {
		return false
	}
	found := false
	a.inspect(e, func(n ast.Node) bool {
		if found || isFunc(n) {
			return false
		}
		switch v := n.(type) {
		case *ast.CallExpression:
			if c := a.callee(v.Callee); c.mod != "" && slices.Contains(a.spec.Sources, c.mod) {
				found = true
			}
		case *ast.Identifier:
			found = a.tainted[v.Name.String()] || a.objects[v.Name.String()]
		case *ast.DotExpression:
			prop := v.Identifier.Name.String()
			if a.sourceObject(v.Left) {
				found = secretProp(prop)
				return false
			}
			found = credentialName.MatchString(prop)
		case *ast.BracketExpression:
			if s, ok := v.Member.(*ast.StringLiteral); ok {
				if a.sourceObject(v.Left) {
					found = secretProp(s.Value.String())
					return false
				}
				found = credentialName.MatchString(s.Value.String())
			}
		}
		return !found
	})
	return found
}

func (a *analyzer) sink(c callee) bool {
	for _, s := range a.spec.Sinks {
		if mod, ok := strings.CutSuffix(s, ".*"); ok {
			if c.mod == mod {
				return true
			}
		} else if c.mod == "" && c.name == s {
			return true
		}
	}
	return false
}

func (a *analyzer) taint() bool {
	for range 8 {
		before := len(a.tainted) + len(a.objects)
		ok := a.inspect(a.prog, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.Binding:
				if v.Initializer != nil {
					a.bindSecret(v.Target, v.Initializer)
				}
			case *ast.AssignExpression:
				a.bindSecret(v.Left, v.Right)
			}
			return true
		})
		if !ok {
			return false
		}
		if len(a.tainted)+len(a.objects) == before {
			break
		}
	}
	return a.inspect(a.prog, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpression)
		if !ok {
			return true
		}
		c := a.callee(call.Callee)
		if !a.sink(c) {
			return true
		}
		args := call.ArgumentList
		if c.mod == "" && c.name == "step" {
			args = args[:min(len(args), 1)]
		}
		for _, arg := range args {
			if a.secret(arg) {
				a.report(call, SeverityError, "a sign-in code, password or token reaches "+c.full()+"; never log, show or store codes and credentials")
				break
			}
		}
		return true
	})
}

func (a *analyzer) reachable(impl ast.Node) []ast.Node {
	bodies := []ast.Node{impl}
	seen := map[ast.Node]bool{impl: true}
	for i := 0; i < len(bodies) && i < 200; i++ {
		a.inspect(bodies[i], func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpression); ok {
				if c := a.callee(call.Callee); c.local {
					if h, ok := a.helpers[c.name]; ok && !seen[h] {
						seen[h] = true
						bodies = append(bodies, h)
					}
				}
			}
			return true
		})
	}
	return bodies
}

func (a *analyzer) host(u string) (string, bool) {
	p, err := url.Parse(u)
	if err != nil || p.Host == "" {
		return "", false
	}
	return p.Hostname(), true
}

func (a *analyzer) function(f LintFn, impl ast.Node) bool {
	for _, body := range a.reachable(impl) {
		ok := a.inspect(body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpression)
			if !ok {
				return true
			}
			c := a.callee(call.Callee)
			if c.mod == "" {
				return true
			}
			h, known := a.spec.Modules[c.mod][c.name]
			if known && h.Mutates && !f.Mutates {
				a.report(call, SeverityError, fmt.Sprintf("%s calls %s, which changes things; add mutates: true to its spec", f.Name, c.full()))
			}
			if known && h.Need != "" && !Granted(f.Needs, h.Need) {
				a.report(call, SeverityError, fmt.Sprintf("%s calls %s, which needs %q; add it to needs", f.Name, c.full(), h.Need))
			}
			if i, ok := a.spec.HostArgs[c.full()]; ok {
				a.hostArg(f, c, call, i)
			}
			if p, ok := a.spec.Packages[c.full()]; ok {
				if pkg, lit := stringArg(call.ArgumentList, p.Arg); lit && !Granted(f.Needs, p.Need+pkg) {
					a.report(call, SeverityError, fmt.Sprintf("%s opens %s, which is not in its needs; add %q", f.Name, pkg, p.Need+pkg))
				}
			}
			return true
		})
		if !ok {
			return false
		}
	}
	return a.order(f, impl)
}

func (a *analyzer) hostArg(f LintFn, c callee, call *ast.CallExpression, i int) {
	s, lit := stringArg(call.ArgumentList, i)
	host, ok := a.host(s)
	switch {
	case ok && !fetch.HostAllowed(fetch.Policy{Allow: a.spec.Hosts}, host):
		a.report(call, SeverityError, fmt.Sprintf("%s calls %s on %s, which is not in meta.hosts", f.Name, c.full(), host))
	case !ok && !lit:
		a.report(call, SeverityWarning, fmt.Sprintf("%s calls %s on an address built at run time; start it with a literal https://host/ from meta.hosts", f.Name, c.full()))
	}
}

type ordering struct {
	a        *analyzer
	f        LintFn
	impl     ast.Node
	severity string
	depth    int
	pending  ast.Node
	what     string
}

func (o *ordering) flag() {
	if o.pending != nil {
		o.a.report(o.pending, o.severity, fmt.Sprintf("%s: %s is not followed by a checkpoint before the next action or the end; add checkpoint(…) so a wrong screen stops the run here", o.f.Name, o.what))
	}
	o.pending = nil
}

func (o *ordering) args(list []ast.Expression) {
	for _, arg := range list {
		o.a.inspect(arg, o.visit)
	}
}

func (o *ordering) visit(n ast.Node) bool {
	switch v := n.(type) {
	case *ast.FunctionLiteral, *ast.ArrowFunctionLiteral:
		if n == o.impl {
			return true
		}
		o.depth++
		o.a.inspect(n, func(m ast.Node) bool { return m == n || o.visit(m) })
		o.depth--
		return false
	case *ast.ReturnStatement:
		if o.depth > 0 {
			return true
		}
		if v.Argument != nil {
			o.a.inspect(v.Argument, o.visit)
		}
		o.flag()
		return false
	case *ast.CallExpression:
		c := o.a.callee(v.Callee)
		switch {
		case c.mod == "" && (c.name == "checkpoint" || c.name == "checkpoint.soft" || c.name == "assert"):
			o.args(v.ArgumentList)
			o.pending = nil
			return false
		case c.mod != "" && slices.Contains(o.a.spec.Actions, c.mod) && o.a.spec.Modules[c.mod][c.name].Mutates:
			o.args(v.ArgumentList)
			o.flag()
			o.pending, o.what = v, c.full()
			return false
		}
	}
	return true
}

func (a *analyzer) order(f LintFn, impl ast.Node) bool {
	o := &ordering{a: a, f: f, impl: impl, severity: SeverityWarning}
	if slices.Contains(a.spec.Strict, f.Name) {
		o.severity = SeverityError
	}
	ok := a.inspect(impl, o.visit)
	o.flag()
	return ok
}
