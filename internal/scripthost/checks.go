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

	MaxChecks     = 2000
	maxCheckNodes = 500_000
	maxCheckArg   = 4000
)

// Check is one checkpoint, checkpoint.soft or assert call found in a skill's code.
type Check struct {
	File string            `json:"file"`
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
					if k := checkKind(c.Callee); k != "" {
						out = append(out, checkOf(name, k, c, src))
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
