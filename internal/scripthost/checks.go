package scripthost

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
)

const (
	CheckHard   = "checkpoint"
	CheckSoft   = "soft"
	CheckAssert = "assert"
	// CheckApp is a call that moves to an app (withApp, switchTo, devices.launch); its
	// Name is the package when written as a literal.
	CheckApp = "app"
	// CheckUses is a call that needs a device resource; its Name is the resource
	// (clipboard for devices.paste, keyboard for devices.text).
	CheckUses = "uses"

	MaxChecks     = 2000
	maxCheckNodes = 500_000
	maxCheckArg   = 4000
)

// Check is one checkpoint, checkpoint.soft or assert call, or one call that moves to an
// app, found in a skill's code.
type Check struct {
	File string            `json:"file"`
	Line int               `json:"line,omitempty"`
	Kind string            `json:"kind"`
	Name string            `json:"name"`
	Args map[string]string `json:"args"`
}

func checkFile(name string) bool {
	return (strings.HasSuffix(name, ".ts") || strings.HasSuffix(name, ".js")) && !strings.HasSuffix(name, ".test.ts") && !strings.HasSuffix(name, ".test.js")
}

func (h *Host) Checks(ctx context.Context, files Files) ([]Check, error) {
	out := []Check{}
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
		found, err := checksIn(name, js)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
		if len(out) > MaxChecks {
			return nil, ErrTooLarge
		}
	}
	return out, nil
}

func checksIn(name, js string) ([]Check, error) {
	prog, err := parser.ParseFile(nil, name, js, 0)
	if err != nil {
		return nil, &CompileError{File: name, Messages: []string{ProblemMessage(err.Error())}}
	}
	src := func(n ast.Node) string {
		a, b := int(n.Idx0())-1, int(n.Idx1())-1
		if a < 0 || b > len(js) || a > b {
			return ""
		}
		s := strings.Join(strings.Fields(js[a:b]), " ")
		if len(s) > maxCheckArg {
			s = s[:maxCheckArg]
		}
		return s
	}
	var out []Check
	nodes := 0
	var walk func(v reflect.Value) bool
	walk = func(v reflect.Value) bool {
		nodes++
		if nodes > maxCheckNodes {
			return false
		}
		switch v.Kind() {
		case reflect.Interface, reflect.Pointer:
			if v.IsNil() {
				return true
			}
			if v.Kind() == reflect.Pointer {
				if c, ok := reflect.TypeAssert[*ast.CallExpression](v); ok {
					line := prog.File.Position(int(c.Idx0()) - prog.File.Base()).Line
					if k := checkKind(c.Callee); k != "" {
						ch := checkOf(name, k, c, src)
						ch.Line = line
						out = append(out, ch)
					} else if call, arg := appCall(c.Callee); call != "" {
						out = append(out, appCheck(name, line, call, arg, c, src))
					} else if r := usesCall(c.Callee); r != "" {
						out = append(out, Check{File: name, Line: line, Kind: CheckUses, Name: r, Args: map[string]string{}})
					}
				}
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
	if !walk(reflect.ValueOf(prog)) {
		return nil, ErrTooLarge
	}
	return out, nil
}

func checkKind(callee ast.Expression) string {
	switch c := callee.(type) {
	case *ast.SequenceExpression:
		if len(c.Sequence) > 0 {
			return checkKind(c.Sequence[len(c.Sequence)-1])
		}
	case *ast.Identifier:
		return checkName(c.Name.String())
	case *ast.DotExpression:
		if c.Identifier.Name.String() == "soft" && checkKind(c.Left) == CheckHard {
			return CheckSoft
		}
		if _, ok := c.Left.(*ast.Identifier); ok {
			return checkName(c.Identifier.Name.String())
		}
	}
	return ""
}

func checkName(n string) string {
	switch n {
	case "checkpoint":
		return CheckHard
	case "assert":
		return CheckAssert
	}
	return ""
}

func checkOf(file, kind string, c *ast.CallExpression, src func(ast.Node) string) Check {
	ch := Check{File: file, Kind: kind, Args: map[string]string{}}
	args := c.ArgumentList
	if len(args) > 0 {
		if s, ok := args[0].(*ast.StringLiteral); ok {
			ch.Name = s.Value.String()
		} else {
			ch.Name = src(args[0])
		}
	}
	if len(args) < 2 {
		return ch
	}
	if kind == CheckAssert {
		ch.Args["cond"] = src(args[1])
		return ch
	}
	obj, ok := args[1].(*ast.ObjectLiteral)
	if !ok {
		ch.Args["*"] = src(args[1])
		return ch
	}
	for _, p := range obj.Value {
		pk, ok := p.(*ast.PropertyKeyed)
		if !ok || pk.Computed {
			ch.Args["*"] += src(p)
			continue
		}
		key := ""
		switch k := pk.Key.(type) {
		case *ast.StringLiteral:
			key = k.Value.String()
		case *ast.Identifier:
			key = k.Name.String()
		default:
			key = src(pk.Key)
		}
		ch.Args[key] = src(pk.Value)
	}
	return ch
}

func appCall(callee ast.Expression) (string, int) {
	switch c := callee.(type) {
	case *ast.SequenceExpression:
		if len(c.Sequence) > 0 {
			return appCall(c.Sequence[len(c.Sequence)-1])
		}
	case *ast.Identifier:
		if n := c.Name.String(); n == "withApp" || n == "switchTo" {
			return n, 0
		}
	case *ast.DotExpression:
		n := c.Identifier.Name.String()
		_, plain := c.Left.(*ast.Identifier)
		switch {
		case (n == "withApp" || n == "switchTo") && (plain || namesDevices(c.Left)):
			return n, 0
		case n == "launch" && namesDevices(c.Left):
			return n, 1
		}
	}
	return "", 0
}

func usesCall(callee ast.Expression) string {
	switch c := callee.(type) {
	case *ast.SequenceExpression:
		if len(c.Sequence) > 0 {
			return usesCall(c.Sequence[len(c.Sequence)-1])
		}
	case *ast.DotExpression:
		if !namesDevices(c.Left) {
			return ""
		}
		switch c.Identifier.Name.String() {
		case "paste":
			return "clipboard"
		case "text":
			return "keyboard"
		}
	}
	return ""
}

func namesDevices(e ast.Expression) bool {
	switch x := e.(type) {
	case *ast.Identifier:
		return x.Name.String() == "devices"
	case *ast.DotExpression:
		return x.Identifier.Name.String() == "devices"
	}
	return false
}

func appCheck(file string, line int, call string, arg int, c *ast.CallExpression, src func(ast.Node) string) Check {
	ch := Check{File: file, Line: line, Kind: CheckApp, Args: map[string]string{"call": call}}
	if call == "launch" && len(c.ArgumentList) > 2 {
		// launch(device, display, package) is how skills called it while servers had several devices.
		if _, ok := c.ArgumentList[2].(*ast.StringLiteral); ok {
			arg = 2
		}
	}
	if arg < len(c.ArgumentList) {
		if s, ok := c.ArgumentList[arg].(*ast.StringLiteral); ok {
			ch.Name = s.Value.String()
		} else {
			ch.Args["*"] = src(c.ArgumentList[arg])
		}
	}
	return ch
}
