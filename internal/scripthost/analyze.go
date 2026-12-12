package scripthost

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strconv"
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
// modules give secrets, where secrets must not go, which modules act on a screen and
// the skill's meta.needs, if it lists any.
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
	MetaNeeds []string                       `json:"metaNeeds,omitempty"`
}

var credentialName = regexp.MustCompile(`(?i)^(password|passwd|passcode|pin|otp|secret|client_?secret|token|access_?token|refresh_?token|id_?token|auth_?token|api_?key|cookie|set-cookie|authorization)$`)

func Granted(granted []string, need string) bool {
	return Env{Granted: granted}.granted(need)
}

func (h *Host) Analyze(ctx context.Context, files Files, spec LintSpec) ([]Problem, error) {
	l := &linter{spec: spec, files: map[string]*analyzer{}, seen: map[string]bool{}, summaries: map[ast.Node]*summary{}, resolved: map[symbol]resolved{}}
	var names []string
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if checkFile(name) && Lintable(name, files[name]) {
			names = append(names, name)
		}
	}
	for _, name := range names {
		if ctx.Err() != nil {
			return nil, ErrTimeout
		}
		js, _, err := h.compiler.compile(name, files[name])
		if err != nil {
			return nil, err
		}
		a, err := l.parse(name, js, names)
		if err != nil {
			return nil, err
		}
		l.files[name] = a
	}
	for _, name := range names {
		if ctx.Err() != nil {
			return nil, ErrTimeout
		}
		if err := l.files[name].analyze(); err != nil {
			return nil, err
		}
	}
	return SortProblems(l.out), nil
}

type linter struct {
	spec      LintSpec
	files     map[string]*analyzer
	summaries map[ast.Node]*summary
	resolved  map[symbol]resolved
	steps     int
	seen      map[string]bool
	out       []Problem
}

type hostCall struct {
	call *ast.CallExpression
	c    callee
}

type body struct {
	a *analyzer
	n ast.Node
}

type summary struct {
	calls []hostCall
	refs  []body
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
	l        *linter
	name     string
	prog     *ast.Program
	spec     LintSpec
	budget   int
	popcan   map[string]bool
	helpers  map[string]ast.Node
	fns      map[string]ast.Node
	imports  map[string]string
	exports  map[string]ast.Expression
	stars    []string
	tainted  map[string]bool
	objects  map[string]bool
	literals map[string]*ast.ObjectLiteral
}

func (l *linter) parse(name, js string, names []string) (*analyzer, error) {
	prog, err := parser.ParseFile(nil, name, js, 0)
	if err != nil {
		return nil, &CompileError{File: name, Messages: []string{ProblemMessage(err.Error())}}
	}
	a := &analyzer{
		l: l, name: name, prog: prog, spec: l.spec, budget: 4 * maxCheckNodes,
		popcan: map[string]bool{}, helpers: map[string]ast.Node{}, fns: map[string]ast.Node{}, imports: map[string]string{}, exports: map[string]ast.Expression{},
		tainted: map[string]bool{}, objects: map[string]bool{}, literals: map[string]*ast.ObjectLiteral{},
	}
	a.collect(names)
	return a, nil
}

func (a *analyzer) analyze() error {
	if !a.forbidden() || !a.taint() {
		return ErrTooLarge
	}
	for _, f := range a.spec.Functions {
		impl, ok := a.fns[f.Name]
		if !ok {
			continue
		}
		if !a.function(f, impl) {
			return ErrTooLarge
		}
	}
	return nil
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

func (a *analyzer) position(n ast.Node) (int, int) {
	line, col := 1, 1
	if a.prog.File != nil {
		p := a.prog.File.Position(int(n.Idx0()))
		line, col = max(p.Line, 1), max(p.Column, 1)
	}
	return line, col
}

func (a *analyzer) report(n ast.Node, severity, msg string) {
	line, col := a.position(n)
	p := Problem{File: a.name, Line: line, Column: col, Severity: severity, Message: ProblemMessage(msg)}
	key := fmt.Sprintf("%s:%d:%d:%s", p.File, p.Line, p.Column, p.Message)
	if a.l.seen[key] || len(a.l.out) >= MaxProblems {
		return
	}
	a.l.seen[key] = true
	a.l.out = append(a.l.out, p)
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

func calls(e ast.Expression, name string) (*ast.CallExpression, bool) {
	c, ok := e.(*ast.CallExpression)
	if !ok {
		return nil, false
	}
	id, ok := c.Callee.(*ast.Identifier)
	return c, ok && id.Name.String() == name
}

func resolveImport(spec, from string, names []string) (string, bool) {
	if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") {
		return "", false
	}
	clean, err := CleanPath(path.Join(path.Dir(from), spec))
	if err != nil {
		return "", false
	}
	for _, c := range []string{clean, clean + ".ts", clean + ".js", clean + "/index.ts"} {
		if slices.Contains(names, c) {
			return c, true
		}
	}
	return "", false
}

func (a *analyzer) required(e ast.Expression, names []string) (string, bool) {
	if c, ok := calls(e, "__toESM"); ok && len(c.ArgumentList) > 0 {
		e = c.ArgumentList[0]
	}
	c, ok := calls(e, "require")
	if !ok {
		return "", false
	}
	s, ok := stringArg(c.ArgumentList, 0)
	if !ok {
		return "", false
	}
	return resolveImport(s, a.name, names)
}

func (a *analyzer) exported(st ast.Statement, names []string) {
	es, ok := st.(*ast.ExpressionStatement)
	if !ok {
		return
	}
	if c, ok := calls(es.Expression, "__reExport"); ok && len(c.ArgumentList) > 1 {
		if file, ok := a.required(c.ArgumentList[1], names); ok && !slices.Contains(a.stars, file) {
			a.stars = append(a.stars, file)
		}
		return
	}
	c, ok := calls(es.Expression, "__export")
	if !ok || len(c.ArgumentList) < 2 {
		return
	}
	obj, ok := c.ArgumentList[1].(*ast.ObjectLiteral)
	if !ok {
		return
	}
	for _, p := range obj.Value {
		pk, ok := p.(*ast.PropertyKeyed)
		if !ok {
			continue
		}
		var key string
		switch k := pk.Key.(type) {
		case *ast.StringLiteral:
			key = k.Value.String()
		case *ast.Identifier:
			key = k.Name.String()
		default:
			continue
		}
		if fl, ok := pk.Value.(*ast.ArrowFunctionLiteral); ok {
			if eb, ok := fl.Body.(*ast.ExpressionBody); ok {
				a.exports[key] = eb.Expression
			}
		}
	}
}

func (a *analyzer) collect(names []string) {
	bind := func(name string, init ast.Expression) {
		if file, ok := a.required(init, names); ok {
			a.imports[name] = file
			return
		}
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
		case *ast.ObjectLiteral:
			a.literals[name] = v
		}
	}
	for _, st := range a.prog.Body {
		a.exported(st, names)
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

const maxReachable = 500

type value struct {
	a      *analyzer
	n      ast.Node
	object bool
	ns     string
}

func (v value) fn() bool {
	return v.n != nil && !v.object
}

type symbol struct{ file, sym string }

type resolved struct {
	v  value
	ok bool
}

const (
	maxResolveDepth = 32
	maxResolveSteps = 4 * maxCheckNodes
)

func (a *analyzer) local(name string) (value, bool) {
	if h, ok := a.helpers[name]; ok {
		return value{a: a, n: h}, true
	}
	if h, ok := a.fns[name]; ok {
		return value{a: a, n: h}, true
	}
	if o, ok := a.literals[name]; ok {
		return value{a: a, n: o, object: true}, true
	}
	if file, ok := a.imports[name]; ok {
		return value{ns: file}, true
	}
	return value{}, false
}

func (l *linter) step() bool {
	l.steps++
	return l.steps <= maxResolveSteps
}

func (a *analyzer) resolve(e ast.Expression, seen map[symbol]bool, depth int) (value, bool) {
	if depth > maxResolveDepth || !a.l.step() {
		return value{}, false
	}
	switch v := e.(type) {
	case *ast.Identifier:
		return a.local(v.Name.String())
	case *ast.DotExpression:
		left, ok := a.resolve(v.Left, seen, depth+1)
		if !ok {
			return value{}, false
		}
		return a.l.member(left, v.Identifier.Name.String(), seen, depth+1)
	case *ast.ObjectLiteral:
		return value{a: a, n: v, object: true}, true
	case *ast.FunctionLiteral, *ast.ArrowFunctionLiteral:
		return value{a: a, n: v}, true
	}
	return value{}, false
}

func (l *linter) member(v value, name string, seen map[symbol]bool, depth int) (value, bool) {
	switch {
	case v.ns != "":
		return l.export(v.ns, name, seen, depth)
	case v.object:
		return v.a.property(v.n.(*ast.ObjectLiteral), name, seen, depth)
	}
	return value{}, false
}

func propertyKey(e ast.Expression) string {
	switch k := e.(type) {
	case *ast.StringLiteral:
		return k.Value.String()
	case *ast.Identifier:
		return k.Name.String()
	}
	return ""
}

func (a *analyzer) property(o *ast.ObjectLiteral, name string, seen map[symbol]bool, depth int) (value, bool) {
	for _, p := range slices.Backward(o.Value) {
		switch p := p.(type) {
		case *ast.PropertyShort:
			if p.Name.Name.String() == name {
				return a.local(name)
			}
		case *ast.PropertyKeyed:
			if p.Computed || (p.Kind != ast.PropertyKindValue && p.Kind != ast.PropertyKindMethod) || propertyKey(p.Key) != name {
				continue
			}
			return a.resolve(p.Value, seen, depth+1)
		}
	}
	return value{}, false
}

func (l *linter) export(file, sym string, seen map[symbol]bool, depth int) (value, bool) {
	k := symbol{file, sym}
	top := len(seen) == 0
	if top {
		if r, ok := l.resolved[k]; ok {
			return r.v, r.ok
		}
	}
	v, ok := l.lookup(k, seen, depth)
	if top && l.steps <= maxResolveSteps {
		l.resolved[k] = resolved{v, ok}
	}
	return v, ok
}

func (l *linter) lookup(k symbol, seen map[symbol]bool, depth int) (value, bool) {
	a, ok := l.files[k.file]
	if !ok || seen[k] || depth > maxResolveDepth || !l.step() {
		return value{}, false
	}
	seen[k] = true
	if e, ok := a.exports[k.sym]; ok {
		return a.resolve(e, seen, depth+1)
	}
	for _, star := range a.stars {
		if v, ok := l.export(star, k.sym, seen, depth+1); ok {
			return v, true
		}
	}
	return value{}, false
}

func (a *analyzer) summarize(n ast.Node) (*summary, bool) {
	if s, ok := a.l.summaries[n]; ok {
		return s, true
	}
	s := &summary{}
	ok := a.inspect(n, func(m ast.Node) bool {
		switch v := m.(type) {
		case *ast.CallExpression:
			c := a.callee(v.Callee)
			if c.mod != "" {
				s.calls = append(s.calls, hostCall{v, c})
			}
			if c.local {
				if h, ok := a.helpers[c.name]; ok {
					s.refs = append(s.refs, body{a, h})
				}
			}
		case *ast.DotExpression:
			if r, ok := a.resolve(v, map[symbol]bool{}, 0); ok && r.fn() {
				s.refs = append(s.refs, body{r.a, r.n})
			}
		}
		return true
	})
	if !ok || a.l.steps > maxResolveSteps {
		return nil, false
	}
	a.l.summaries[n] = s
	return s, true
}

func (a *analyzer) reachable(impl ast.Node) ([]body, []*summary, bool) {
	bodies := []body{{a, impl}}
	var sums []*summary
	seen := map[ast.Node]bool{impl: true}
	for i := 0; i < len(bodies); i++ {
		s, ok := bodies[i].a.summarize(bodies[i].n)
		if !ok {
			return nil, nil, false
		}
		sums = append(sums, s)
		for _, r := range s.refs {
			if !seen[r.n] && len(bodies) < maxReachable {
				seen[r.n] = true
				bodies = append(bodies, r)
			}
		}
	}
	return bodies, sums, true
}

func (a *analyzer) host(u string) (string, bool) {
	p, err := url.Parse(u)
	if err != nil || p.Host == "" {
		return "", false
	}
	return p.Hostname(), true
}

type missingNeed struct {
	a    *analyzer
	call *ast.CallExpression
	name string
	need string
}

func (a *analyzer) function(f LintFn, impl ast.Node) bool {
	bodies, sums, ok := a.reachable(impl)
	if !ok {
		return false
	}
	var missing []missingNeed
	for i, b := range bodies {
		for _, hc := range sums[i].calls {
			c, call := hc.c, hc.call
			h, known := a.spec.Modules[c.mod][c.name]
			if known && h.Mutates && !f.Mutates {
				b.a.report(call, SeverityError, fmt.Sprintf("%s calls %s, which changes things; add mutates: true to its spec", f.Name, c.full()))
			}
			if known && h.Need != "" && !Granted(f.Needs, h.Need) {
				missing = append(missing, missingNeed{b.a, call, c.full(), h.Need})
			}
			if arg, ok := a.spec.HostArgs[c.full()]; ok {
				b.a.hostArg(f, c, call, arg)
			}
			if p, ok := a.spec.Packages[c.full()]; ok {
				if pkg, lit := stringArg(call.ArgumentList, p.Arg); lit && !Granted(f.Needs, p.Need+pkg) {
					missing = append(missing, missingNeed{b.a, call, c.full(), p.Need + pkg})
				}
			}
		}
	}
	a.reportNeeds(f, impl, missing)
	return a.order(f, impl)
}

func (a *analyzer) reportNeeds(f LintFn, impl ast.Node, missing []missingNeed) {
	if len(missing) == 0 {
		return
	}
	at := impl
	var callNames, needs []string
	seen := map[string]bool{}
	for _, m := range missing {
		if at == impl && m.a == a {
			at = m.call
		}
		if !slices.Contains(needs, m.need) {
			needs = append(needs, m.need)
		}
		if seen[m.name] {
			continue
		}
		seen[m.name] = true
		desc := m.name
		if m.a != a {
			line, _ := m.a.position(m.call)
			desc += fmt.Sprintf(" (%s:%d)", m.a.name, line)
		}
		callNames = append(callNames, desc)
	}
	const shown = 4
	if len(callNames) > shown+1 {
		callNames = append(callNames[:shown], fmt.Sprintf("%d more", len(callNames)-shown))
	}
	list := callNames[0]
	if n := len(callNames); n > 1 {
		list = strings.Join(callNames[:n-1], ", ") + " and " + callNames[n-1]
	}
	verb, pronoun := "needs", "it"
	if len(seen) > 1 {
		verb = "need"
	}
	if len(needs) > 1 {
		pronoun = "them"
	}
	quoted := make([]string, len(needs))
	where := "needs"
	for i, n := range needs {
		quoted[i] = strconv.Quote(n)
		if len(a.spec.MetaNeeds) > 0 && !slices.Contains(a.spec.MetaNeeds, n) {
			where = "needs and meta.needs"
		}
	}
	a.report(at, SeverityError, fmt.Sprintf("%s calls %s, which %s %s; add %s to %s", f.Name, list, verb, strings.Join(quoted, ", "), pronoun, where))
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
