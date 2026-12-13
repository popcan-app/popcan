package scripthost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dop251/goja"
)

// DeviceGlobals are functions of the devices module a script also reaches as globals and
// as imports from "popcan".
var DeviceGlobals = []string{"withApp", "switchTo", "atomic"}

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
	if err := s.initRun(p); err != nil {
		return err
	}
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
	if d, ok := p.Get("devices").(*goja.Object); ok {
		for _, k := range DeviceGlobals {
			if v := d.Get(k); v != nil && !goja.IsUndefined(v) {
				_ = p.Set(k, v)
				_ = s.vm.Set(k, v)
			}
		}
	}
	s.popcan = p
	return nil
}

func (s *session) initRun(p *goja.Object) error {
	label := func(c goja.FunctionCall) goja.Value {
		if s.env.Step != nil && !s.describe {
			s.env.Step(truncate(c.Argument(0).String(), 200))
		}
		return goja.Undefined()
	}
	begin := func(c goja.FunctionCall) goja.Value {
		if s.describe {
			s.throw(fmt.Errorf("%w: step", ErrDescribe))
		}
		plan := s.vm.NewObject()
		_ = plan.Set("skip", false)
		if s.env.Run == nil || s.env.Run.Begin == nil {
			return plan
		}
		res, skip, err := s.env.Run.Begin(s.ctx, truncate(c.Argument(0).String(), 200))
		if err != nil {
			s.throw(err)
		}
		if skip {
			_ = plan.Set("skip", true)
			_ = plan.Set("result", s.fromJSON(nullIfEmpty(res)))
		}
		return plan
	}
	end := func(c goja.FunctionCall) goja.Value {
		if s.env.Run == nil || s.env.Run.End == nil {
			return goja.Undefined()
		}
		failed := c.Argument(2).ToBoolean()
		res, err := s.toJSON(c.Argument(1))
		if err != nil || failed {
			res = nil
		}
		s.env.Run.End(s.ctx, truncate(c.Argument(0).String(), 200), res, failed)
		return goja.Undefined()
	}
	mk, ok := goja.AssertFunction(s.prelude.Get("makeStep"))
	if !ok {
		return ErrPanic
	}
	step, err := mk(goja.Undefined(), s.vm.ToValue(label), s.vm.ToValue(begin), s.vm.ToValue(end))
	if err != nil {
		return s.mapErr(err)
	}
	cp := s.vm.ToValue(s.checkpoint(false)).ToObject(s.vm)
	_ = cp.Set("soft", s.checkpoint(true))
	for k, v := range map[string]any{"step": step, "checkpoint": cp, "assert": s.assert} {
		_ = p.Set(k, v)
		_ = s.vm.Set(k, v)
	}
	return nil
}

func nullIfEmpty(b []byte) []byte {
	if len(b) == 0 {
		return []byte("null")
	}
	return b
}

func (s *session) where() (string, int) {
	for _, f := range s.vm.CaptureCallStack(0, nil) {
		if _, ok := s.files[f.SrcName()]; ok {
			return f.SrcName(), f.Position().Line
		}
	}
	return "", 0
}

func (s *session) checkpoint(soft bool) func(goja.FunctionCall) goja.Value {
	return func(c goja.FunctionCall) goja.Value {
		if s.describe {
			s.throw(fmt.Errorf("%w: checkpoint", ErrDescribe))
		}
		s.calls++
		if s.calls > s.env.Limits.MaxHostCalls {
			s.throw(fmt.Errorf("%w: host calls", ErrTooLarge))
		}
		if s.env.Run == nil || s.env.Run.Checkpoint == nil {
			s.throw(fmt.Errorf("%w: checkpoints are not available here", ErrScript))
		}
		opts, err := s.toJSON(c.Argument(1))
		if err != nil {
			s.throw(err)
		}
		file, line := s.where()
		cp := Checkpoint{Name: truncate(c.Argument(0).String(), MaxCheckName), Soft: soft, Opts: opts, File: file, Line: line}
		res, err := s.env.Run.Checkpoint(s.ctx, cp)
		if err != nil {
			if ce, ok := errors.AsType[*CheckpointError](err); ok && ce.File == "" {
				ce.File, ce.Line = file, line
			}
			s.throw(err)
		}
		return s.fromJSON(nullIfEmpty(res))
	}
}

func (s *session) assert(c goja.FunctionCall) goja.Value {
	if c.Argument(1).ToBoolean() {
		return goja.Undefined()
	}
	data, err := s.toJSON(c.Argument(2))
	if err != nil || len(data) > 4096 || string(data) == "null" {
		data = nil
	}
	file, line := s.where()
	s.throw(&CheckpointError{Name: truncate(c.Argument(0).String(), MaxCheckName), Kind: FailAssert, Observed: data, File: file, Line: line})
	return goja.Undefined()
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
		return "", fmt.Errorf("%w: %w: module %q imported by %s; %s", ErrScript, ErrNotFound, clip(spec, 100), from, ImportHint)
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
	if from == "" {
		return "", fmt.Errorf("%w: module %q is not a file of the skill", ErrNotFound, clip(spec, 100))
	}
	return "", fmt.Errorf("%w: %w: module %q imported by %s is not a file of the skill", ErrScript, ErrNotFound, clip(spec, 100), from)
}

const ImportHint = `the SDK module is "popcan" (import { fn, s, devices } from "popcan") and the skill's own files are imported with ./ or ../`

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + "…"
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
