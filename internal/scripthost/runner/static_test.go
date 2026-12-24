package runner_test

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
)

type countingStarter struct {
	runner.Starter
	n    atomic.Int32
	fail atomic.Bool
}

func (c *countingStarter) Start(ctx context.Context) (runner.Conn, error) {
	c.n.Add(1)
	if c.fail.Load() {
		return nil, scripthost.ErrUnavailable
	}
	return c.Starter.Start(ctx)
}

func TestUnchangedFilesAreCheckedOnce(t *testing.T) {
	t.Parallel()
	pool := runner.NewPool(runner.Local{Command: runnertest.Command(t)}, runner.Options{})
	t.Cleanup(func() { _ = pool.Close() })
	s := &countingStarter{Starter: pool}
	h := runner.New(s)
	src := `import { fn, x } from "popcan"; export const meta = { name: "a <b> & c", n: 1.0 }; export const a = fn({ why: "<i>", needs: ["net"] }, () => x.go())`
	files := scripthost.Files{"index.ts": src}
	env := scripthost.Env{Modules: map[string]scripthost.Module{"x": {"go": {Call: func(context.Context, []any) (any, error) { return 1, nil }}}}}
	spec := scripthost.LintSpec{Functions: []scripthost.LintFn{{Name: "a"}}}

	runs := map[string]func() any{
		"describe": func() any {
			d, err := h.Describe(t.Context(), files, "index.ts", env)
			return []any{d, err}
		},
		"lint": func() any { return h.Lint(t.Context(), files) },
		"checks": func() any {
			c, err := h.Checks(t.Context(), files)
			return []any{c, err}
		},
		"analyze": func() any {
			p, err := h.Analyze(t.Context(), files, spec)
			return []any{p, err}
		},
	}
	for name, run := range runs {
		before := s.n.Load()
		first, second := run(), run()
		if got := s.n.Load() - before; got != 1 {
			t.Errorf("%s: %d sessions", name, got)
		}
		if !reflect.DeepEqual(first, second) {
			t.Errorf("%s: %+v then %+v", name, first, second)
		}
	}

	d, _ := h.Describe(t.Context(), files, "index.ts", env)
	d.Functions[0].Needs[0] = "changed"
	if d, _ = h.Describe(t.Context(), files, "index.ts", env); d.Functions[0].Needs[0] != "net" {
		t.Error("a caller changed the stored answer")
	}

	before := s.n.Load()
	files["index.ts"] = src + "\n"
	_ = h.Lint(t.Context(), files)
	_, _ = h.Describe(t.Context(), files, "index.ts", scripthost.Env{})
	_, _ = h.Analyze(t.Context(), files, scripthost.LintSpec{Functions: []scripthost.LintFn{{Name: "b"}}})
	_, _ = h.Analyze(t.Context(), files, scripthost.LintSpec{Functions: []scripthost.LintFn{{Name: "c"}}})
	if got := s.n.Load() - before; got != 4 {
		t.Errorf("changed files, modules or rules: %d sessions, want 4", got)
	}
	before = s.n.Load()
	for range 2 {
		if _, err := h.Call(t.Context(), files, "index.ts", "a", nil, false, scripthost.Env{Modules: env.Modules}); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.n.Load() - before; got != 2 {
		t.Errorf("calls were answered from the cache: %d sessions", got)
	}
}

func TestFailuresAreNotKept(t *testing.T) {
	t.Parallel()
	pool := runner.NewPool(runner.Local{Command: runnertest.Command(t)}, runner.Options{})
	t.Cleanup(func() { _ = pool.Close() })
	s := &countingStarter{Starter: pool}
	s.fail.Store(true)
	h := runner.New(s)
	files := scripthost.Files{"index.ts": "export const a = 1"}
	if _, err := h.Describe(t.Context(), files, "index.ts", scripthost.Env{}); !errors.Is(err, scripthost.ErrUnavailable) {
		t.Fatal(err)
	}
	s.fail.Store(false)
	if _, err := h.Describe(t.Context(), files, "index.ts", scripthost.Env{}); err != nil {
		t.Fatalf("the outage was kept: %v", err)
	}
}
