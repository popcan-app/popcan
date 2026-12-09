package scripthost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/dop251/goja"
)

type session struct {
	host     *Host
	vm       *goja.Runtime
	ctx      context.Context
	env      Env
	files    Files
	cache    map[string]*goja.Object
	prelude  *goja.Object
	popcan   *goja.Object
	calls    int
	logs     int
	mutates  bool
	describe bool
	parse    goja.Callable
	strfy    goja.Callable
}

func (s *session) throw(err error) {
	panic(s.vm.NewGoError(err)) //nolint:forbidigo // goja turns a panic with a JS value into a thrown exception
}

func (s *session) init() error {
	j := s.vm.Get("JSON").ToObject(s.vm)
	s.parse, _ = goja.AssertFunction(j.Get("parse"))
	s.strfy, _ = goja.AssertFunction(j.Get("stringify"))
	v, err := s.vm.RunString(preludeJS)
	if err != nil {
		return s.mapErr(err)
	}
	s.prelude = v.ToObject(s.vm)
	p := s.vm.NewObject()
	for _, k := range []string{"fn", "s", "test", "expect"} {
		_ = p.Set(k, s.prelude.Get(k))
	}
	_ = p.Set("log", s.logFn("info"))
	_ = p.Set("warn", s.logFn("warn"))
	_ = p.Set("step", func(c goja.FunctionCall) goja.Value {
		label := truncate(c.Argument(0).String(), 200)
		if s.env.Step != nil && !s.describe {
			s.env.Step(label)
		}
		return goja.Undefined()
	})
	names := make([]string, 0, len(s.env.Modules))
	for name := range s.env.Modules {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		m := s.vm.NewObject()
		fns := make([]string, 0, len(s.env.Modules[name]))
		for fn := range s.env.Modules[name] {
			fns = append(fns, fn)
		}
		slices.Sort(fns)
		for _, fn := range fns {
			if f := s.env.Modules[name][fn]; f.JS == "" {
				_ = m.Set(fn, s.bind(name+"."+fn, f))
			}
		}
		for _, fn := range fns {
			f := s.env.Modules[name][fn]
			if f.JS == "" {
				continue
			}
			key, _ := json.Marshal(fn)
			install, err := s.vm.RunString("(function (m) { m[" + string(key) + "] = (" + f.JS + ").bind(m); })")
			if err != nil {
				return s.mapErr(err)
			}
			call, ok := goja.AssertFunction(install)
			if !ok {
				return fmt.Errorf("%w: module %s", ErrPanic, name)
			}
			if _, err := call(goja.Undefined(), m); err != nil {
				return s.mapErr(err)
			}
		}
		_ = p.Set(name, m)
	}
	s.popcan = p
	return nil
}

func (s *session) logFn(level string) func(goja.FunctionCall) goja.Value {
	return func(c goja.FunctionCall) goja.Value {
		if s.describe || s.env.Log == nil || s.logs >= s.env.Limits.MaxLogLines {
			return goja.Undefined()
		}
		s.logs++
		parts := make([]string, 0, len(c.Arguments))
		for _, a := range c.Arguments {
			if o, ok := a.(*goja.Object); ok && o.ClassName() != "Error" {
				if b, err := s.strfy(goja.Undefined(), a); err == nil && !goja.IsUndefined(b) {
					parts = append(parts, b.String())
					continue
				}
			}
			parts = append(parts, a.String())
		}
		s.env.Log(Line{Level: level, Text: truncate(strings.Join(parts, " "), 2000)})
		return goja.Undefined()
	}
}

func (s *session) toJSON(v goja.Value) ([]byte, error) {
	if v == nil || goja.IsUndefined(v) {
		return []byte("null"), nil
	}
	out, err := s.strfy(goja.Undefined(), v)
	if err != nil {
		return nil, s.mapErr(err)
	}
	if goja.IsUndefined(out) {
		return []byte("null"), nil
	}
	str := out.String()
	if len(str) > s.env.Limits.MaxValueBytes {
		return nil, fmt.Errorf("%w: value too large", ErrTooLarge)
	}
	return []byte(str), nil
}

func (s *session) fromJSON(b []byte) goja.Value {
	v, err := s.parse(goja.Undefined(), s.vm.ToValue(string(b)))
	if err != nil {
		s.throw(fmt.Errorf("%w: bad host value", ErrScript))
	}
	return v
}

func (s *session) bind(name string, f Func) func(goja.FunctionCall) goja.Value {
	return func(c goja.FunctionCall) goja.Value {
		if s.describe {
			s.throw(fmt.Errorf("%w: %s", ErrDescribe, name))
		}
		s.calls++
		if s.calls > s.env.Limits.MaxHostCalls {
			s.throw(fmt.Errorf("%w: host calls", ErrTooLarge))
		}
		if !s.env.granted(f.Need) {
			s.throw(fmt.Errorf("%w: %s needs %s", ErrCapability, name, f.Need))
		}
		if f.Mutates && !s.mutates {
			s.throw(fmt.Errorf("%w: %s", ErrMutates, name))
		}
		args := make([]any, len(c.Arguments))
		for i, a := range c.Arguments {
			b, err := s.toJSON(a)
			if err != nil {
				s.throw(err)
			}
			var v any
			if err := json.Unmarshal(b, &v); err != nil {
				s.throw(fmt.Errorf("%w: argument", ErrScript))
			}
			args[i] = v
		}
		res, err := f.Call(s.ctx, args)
		if err != nil {
			s.throw(err)
		}
		b, err := json.Marshal(res)
		if err != nil {
			s.throw(fmt.Errorf("%w: host result", ErrScript))
		}
		if len(b) > s.env.Limits.MaxValueBytes {
			s.throw(fmt.Errorf("%w: host result too large", ErrTooLarge))
		}
		return s.fromJSON(b)
	}
}

func (s *session) resolve(spec, from string) (string, error) {
	var p string
	switch {
	case from == "":
		p = spec
	case strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../"):
		p = path.Join(path.Dir(from), spec)
	default:
		return "", fmt.Errorf("%w: module", ErrNotFound)
	}
	clean, err := CleanPath(p)
	if err != nil {
		return "", err
	}
	for _, c := range []string{clean, clean + ".ts", clean + ".js", clean + "/index.ts", clean + ".json"} {
		if _, ok := s.files[c]; ok {
			return c, nil
		}
	}
	return "", fmt.Errorf("%w: module", ErrNotFound)
}

func (s *session) require(spec, from string) (*goja.Object, error) {
	if spec == "popcan" || spec == "popcan/test" {
		return s.popcan, nil
	}
	name, err := s.resolve(spec, from)
	if err != nil {
		return nil, err
	}
	if m, ok := s.cache[name]; ok {
		return m.Get("exports").ToObject(s.vm), nil
	}
	if len(s.cache) >= s.env.Limits.MaxFiles {
		return nil, fmt.Errorf("%w: modules", ErrTooLarge)
	}
	js, err := s.host.compiler.Compile(name, s.files[name])
	if err != nil {
		return nil, err
	}
	prog, err := goja.Compile(name, "(function(exports, require, module){"+js+"\n})", false)
	if err != nil {
		return nil, &CompileError{File: name, Messages: []string{"generated code did not parse"}}
	}
	wrapper, err := s.vm.RunProgram(prog)
	if err != nil {
		return nil, s.mapErr(err)
	}
	fn, ok := goja.AssertFunction(wrapper)
	if !ok {
		return nil, ErrPanic
	}
	module := s.vm.NewObject()
	exports := s.vm.NewObject()
	_ = module.Set("exports", exports)
	s.cache[name] = module
	req := func(c goja.FunctionCall) goja.Value {
		o, err := s.require(c.Argument(0).String(), name)
		if err != nil {
			s.throw(err)
		}
		return o
	}
	if _, err := fn(goja.Undefined(), exports, s.vm.ToValue(req), module); err != nil {
		delete(s.cache, name)
		return nil, s.mapErr(err)
	}
	return module.Get("exports").ToObject(s.vm), nil
}

func (s *session) callPrelude(name string, args ...goja.Value) (json.RawMessage, error) {
	f, ok := goja.AssertFunction(s.prelude.Get(name))
	if !ok {
		return nil, ErrPanic
	}
	v, err := f(goja.Undefined(), args...)
	if err != nil {
		return nil, s.mapErr(err)
	}
	if p, ok := v.Export().(*goja.Promise); ok {
		switch p.State() {
		case goja.PromiseStateFulfilled:
			v = p.Result()
		case goja.PromiseStateRejected:
			return nil, s.mapReason(p.Result())
		default:
			if s.ctx.Err() != nil {
				return nil, ErrTimeout
			}
			return nil, ErrPending
		}
	}
	b, err := s.toJSON(v)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}

func (s *session) mapReason(v goja.Value) error {
	if o, ok := v.(*goja.Object); ok {
		if gv := o.Get("value"); gv != nil {
			if e, ok := gv.Export().(error); ok {
				return knownOr(e)
			}
		}
		if m := o.Get("message"); m != nil && !goja.IsUndefined(m) {
			if o.Get("__popcanNotFound") != nil && o.Get("__popcanNotFound").ToBoolean() {
				return fmt.Errorf("%w: function", ErrNotFound)
			}
			return fmt.Errorf("%w: %s", ErrScript, truncate(m.String(), 2000))
		}
	}
	if v == nil {
		return ErrScript
	}
	return fmt.Errorf("%w: %s", ErrScript, truncate(v.String(), 2000))
}

func knownOr(e error) error {
	for _, k := range []error{ErrCapability, ErrTooLarge, ErrDescribe, ErrMutates, ErrNotFound, ErrTimeout, ErrBadPath, ErrCompile, ErrScript} {
		if errors.Is(e, k) {
			return e
		}
	}
	return fmt.Errorf("%w: %s", ErrScript, truncate(e.Error(), 2000))
}

func (s *session) mapErr(err error) error {
	if ie, ok := errors.AsType[*goja.InterruptedError](err); ok {
		if e, ok := ie.Value().(error); ok {
			return e
		}
		return ErrTimeout
	}
	if _, ok := errors.AsType[*goja.StackOverflowError](err); ok {
		return fmt.Errorf("%w: call stack", ErrTooLarge)
	}
	if ex, ok := errors.AsType[*goja.Exception](err); ok {
		if s.ctx.Err() != nil {
			return ErrTimeout
		}
		return s.mapReason(ex.Value())
	}
	if _, ok := errors.AsType[*CompileError](err); ok {
		return err
	}
	return knownOr(err)
}
