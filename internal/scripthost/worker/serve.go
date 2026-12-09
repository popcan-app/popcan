package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
)

const (
	MaxStackBytes = 128 << 20
	MaxHeapBytes  = 512 << 20
	heapEvery     = 50 * time.Millisecond
)

type child struct {
	out     io.Writer
	replies chan fromParent
	host    *scripthost.Host
}

func liveHeap() uint64 {
	n := scripthost.HeapBytes()
	if n > MaxHeapBytes {
		runtime.GC()
		n = scripthost.HeapBytes()
	}
	return n
}

func Serve(in io.Reader, out io.Writer) error {
	debug.SetMaxStack(MaxStackBytes)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	guard := scripthost.NewHeapGuard(MaxHeapBytes, liveHeap)
	go guard.Run(ctx, heapEvery)
	c := &child{out: out, replies: make(chan fromParent, 1), host: scripthost.New(nil, guard)}
	requests := make(chan *request, 1)
	ended := make(chan error, 2)
	go func() { ended <- c.read(in, requests) }()
	go func() { ended <- c.work(ctx, requests) }()
	t := time.NewTicker(heapEvery)
	defer t.Stop()
	for {
		select {
		case err := <-ended:
			return err
		case <-t.C:
			if liveHeap() > 2*MaxHeapBytes {
				return errMemory
			}
		}
	}
}

func (c *child) read(in io.Reader, requests chan<- *request) error {
	for {
		var m fromParent
		if err := readFrame(in, &m); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if m.Request != nil {
			requests <- m.Request
		} else {
			c.replies <- m
		}
	}
}

func (c *child) work(ctx context.Context, requests <-chan *request) error {
	for r := range requests {
		err := writeFrame(c.out, c.exec(ctx, r))
		if errors.Is(err, scripthost.ErrTooLarge) {
			err = writeFrame(c.out, fromWorker{Kind: kindDone, Err: encodeError(fmt.Errorf("%w: result", scripthost.ErrTooLarge))})
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (c *child) ask(m fromWorker) (fromParent, error) {
	if err := writeFrame(c.out, m); err != nil {
		return fromParent{}, fmt.Errorf("%w: arguments", scripthost.ErrTooLarge)
	}
	return <-c.replies, nil
}

func (c *child) hostCall(module, fn string) func(context.Context, []any) (any, error) {
	return func(_ context.Context, args []any) (any, error) {
		m := fromWorker{Kind: kindHost, Module: module, Fn: fn, Args: make([]json.RawMessage, len(args))}
		for i, a := range args {
			b, err := json.Marshal(a)
			if err != nil {
				return nil, fmt.Errorf("%w: argument", scripthost.ErrScript)
			}
			m.Args[i] = b
		}
		r, err := c.ask(m)
		if err != nil {
			return nil, err
		}
		if r.Err != nil {
			return nil, decodeError(r.Err)
		}
		return r.Value, nil
	}
}

func (c *child) env(r *request) scripthost.Env {
	env := scripthost.Env{Granted: r.Granted, Limits: r.Limits, Modules: map[string]scripthost.Module{}}
	for name, fns := range r.Modules {
		m := scripthost.Module{}
		for fn, f := range fns {
			m[fn] = scripthost.Func{Need: f.Need, Mutates: f.Mutates, Call: c.hostCall(name, fn), JS: f.JS}
		}
		env.Modules[name] = m
	}
	if r.Now {
		env.Now = func() time.Time {
			m, _ := c.ask(fromWorker{Kind: kindNow})
			return time.Unix(0, m.Nanos)
		}
	}
	if r.Rand {
		env.Rand = func() float64 {
			m, _ := c.ask(fromWorker{Kind: kindRand})
			return m.Number
		}
	}
	if r.Log {
		env.Log = func(l scripthost.Line) { _ = writeFrame(c.out, fromWorker{Kind: kindLog, Line: l}) }
	}
	if r.Step {
		env.Step = func(label string) { _ = writeFrame(c.out, fromWorker{Kind: kindStep, Label: label}) }
	}
	if r.Run {
		env.Run = c.run()
	}
	return env
}

func (c *child) run() *scripthost.Run {
	return &scripthost.Run{
		Checkpoint: func(_ context.Context, cp scripthost.Checkpoint) (json.RawMessage, error) {
			r, err := c.ask(fromWorker{Kind: kindCheck, Checkpoint: &cp})
			if err != nil {
				return nil, err
			}
			if r.Err != nil {
				return nil, decodeError(r.Err)
			}
			return r.Value, nil
		},
		Begin: func(_ context.Context, name string) (json.RawMessage, bool, error) {
			r, err := c.ask(fromWorker{Kind: kindBegin, Label: name})
			if err != nil {
				return nil, false, err
			}
			if r.Err != nil {
				return nil, false, decodeError(r.Err)
			}
			return r.Value, r.Skip, nil
		},
		End: func(_ context.Context, name string, result json.RawMessage, failed bool) {
			_ = writeFrame(c.out, fromWorker{Kind: kindEnd, Label: name, Value: result, Failed: failed})
		},
	}
}

func (c *child) exec(ctx context.Context, r *request) fromWorker {
	files := make(scripthost.Files, len(r.Files))
	for name, b := range r.Files {
		files[name] = string(b)
	}
	out := fromWorker{Kind: kindDone}
	var err error
	switch r.Op {
	case opDescribe:
		var d scripthost.Description
		d, err = c.host.Describe(ctx, files, r.Entry, c.env(r))
		out.Description = &d
	case opCall:
		out.Value, err = c.host.Call(ctx, files, r.Entry, r.Fn, r.Params, r.Mutates, c.env(r))
	case opTest:
		out.Outcomes, err = c.host.Test(ctx, files, r.Entry, c.env(r))
	case opLint:
		out.Problems = c.host.Lint(ctx, files)
	case opChecks:
		out.Checks, err = c.host.Checks(ctx, files)
	case opAnalyze:
		if r.Spec == nil {
			err = errFrame
			break
		}
		out.Problems, err = c.host.Analyze(ctx, files, *r.Spec)
	default:
		err = errFrame
	}
	out.Err = encodeError(err)
	return out
}
