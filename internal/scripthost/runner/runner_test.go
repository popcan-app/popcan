package runner_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
	"github.com/popcan-app/popcan/internal/scripthost/scripthosttest"
)

func TestSuite(t *testing.T) {
	t.Parallel()
	scripthosttest.Run(t, func(t *testing.T) scripthost.Engine { return runnertest.New(t) })
}

func fill(unit string) string {
	return strings.Repeat(unit, (scripthost.DefaultLimits().MaxSourceBytes-100)/len(unit))
}

func hostileSources() map[string]string {
	return map[string]string{
		"paren":      fill("("),
		"bracket":    fill("["),
		"brace":      fill("{"),
		"object":     "x=" + fill("{a:"),
		"not":        fill("!"),
		"arrow":      "x=" + fill("a=>"),
		"ternary":    fill("a?a:") + "a",
		"assign":     fill("a=") + "a",
		"power":      fill("a**") + "a",
		"plus":       fill("a+") + "a",
		"comma":      fill("a,") + "a",
		"member":     "a" + fill(".a"),
		"call":       "a" + fill("()"),
		"index":      "a" + fill("[0]"),
		"tag":        "a" + fill("``"),
		"template":   fill("`${"),
		"elseIf":     fill("if(a);else "),
		"label":      fill("a:"),
		"typeUnion":  "type a=" + fill("a|") + "a",
		"namespace":  "namespace a" + fill(".a") + "{}",
		"regexpPair": "export const a=/" + strings.Repeat("(", 250<<10) + strings.Repeat(")", 250<<10) + "/",
		"optional":   "a" + fill("?.a"),
		"redeclare":  fill("let a;"),
		"dupCase":    "switch(a){" + fill("case 1:") + "}",
		"assignment": "const a=1;" + fill("a=1;"),
	}
}

func TestHostileSources(t *testing.T) {
	t.Parallel()
	h := runnertest.New(t)
	for name, src := range hostileSources() {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, derr := h.Describe(t.Context(), scripthost.Files{"index.ts": src}, "index.ts", scripthost.Env{Limits: scripthost.Limits{Timeout: 2 * time.Second}})
			if errors.Is(derr, scripthost.ErrPanic) {
				t.Errorf("describe: %v", derr)
			}
			if _, err := h.Analyze(t.Context(), scripthost.Files{"index.ts": src}, scripthost.LintSpec{}); errors.Is(err, scripthost.ErrPanic) {
				t.Errorf("analyze: %v", err)
			}
			ps := h.Lint(t.Context(), scripthost.Files{"notes.ts": src, "zlast.ts": "export const = 1"})
			last := len(ps) > 0 && ps[len(ps)-1].File == "zlast.ts"
			if !last && len(ps) < scripthost.MaxProblems {
				t.Errorf("the file after a hostile one was not checked: %+v", ps)
			}
		})
	}
}

func TestHostileScripts(t *testing.T) {
	t.Parallel()
	const deep = `let a: any = []; for (let i = 0; i < 3e6; i++) a = [a];`
	cases := map[string]struct {
		body string
		err  error
	}{
		"eval":           {`return eval("(".repeat(3e6))`, scripthost.ErrTooLarge},
		"function":       {`return new Function("(".repeat(3e6))`, scripthost.ErrTooLarge},
		"flatten":        {deep + `return a.flat(Infinity).length`, scripthost.ErrTooLarge},
		"regexp":         {`return new RegExp("(".repeat(3e6) + ")".repeat(3e6)).source.length`, scripthost.ErrScript},
		"backtracking":   {`return /(?=a)(a+)+$/.test("a".repeat(60) + "b")`, nil},
		"uninterrupted":  {`Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0)`, scripthost.ErrTimeout},
		"memory":         {`const a = []; for (;;) a.push(new Uint8Array(1 << 20).fill(1))`, scripthost.ErrTooLarge},
		"endless":        {`for (;;) {}`, scripthost.ErrTimeout},
		"parse":          {`return JSON.parse("[".repeat(3e6)).length`, scripthost.ErrScript},
		"oversized args": {`const s = "a".repeat(3 << 20); return x.echo(s, s, s, s, s, s, s, s, s, s, s, s)`, scripthost.ErrTooLarge},
	}
	mods := map[string]scripthost.Module{"x": {"echo": {Call: func(context.Context, []any) (any, error) { return 1, nil }}}}
	h := runnertest.New(t)
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := scripthost.Files{"index.ts": `import { fn, x } from "popcan"; export const run = fn({}, () => {` + c.body + `})`}
			start := time.Now()
			_, err := h.Call(t.Context(), src, "index.ts", "run", nil, false, scripthost.Env{Modules: mods, Limits: scripthost.Limits{Timeout: 4 * time.Second}})
			if !errors.Is(err, c.err) && !errors.Is(err, scripthost.ErrTimeout) {
				t.Errorf("got %v, want %v", err, c.err)
			}
			if d := time.Since(start); d > 10*time.Second {
				t.Errorf("took %v", d)
			}
		})
	}
}

// It is about size, depth and memory. The product's limit is of the clock, which a busy machine uses up without the
// files' fault, so here a process is limited in processor time. That grows on a busy machine too, about three times.
func TestLargeFilesStillWork(t *testing.T) {
	t.Parallel()
	own := []string{"/bin/sh", "-c", fmt.Sprintf(`ulimit -t %d && exec "$0" "$@"`, int(runner.MaxLint.Seconds()))}
	p := runner.NewPool(runner.Local{Command: append(own, runnertest.Command(t)...)}, runner.Options{Wait: largeWait})
	t.Cleanup(func() { _ = p.Close() })
	h := runner.New(p)
	limit := scripthost.DefaultLimits().MaxSourceBytes
	build := func(head, line, tail string) string {
		return head + strings.Repeat(line, (limit-len(head)-len(tail))/len(line)) + tail
	}
	var chain strings.Builder
	for i := range 3000 {
		fmt.Fprintf(&chain, "if (n === %d) return %d\n else ", i, i)
	}
	files := scripthost.Files{
		"index.ts": build(`import { fn } from "popcan"
import { rows } from "./rows"
import { text } from "./text"
import data from "./data.json"
import { pick } from "./pick"
export const size = fn({}, () => [rows.length > 1000, text.length > 1000, data.length > 1000, pick(2999)])
`, "void [1, 2, { a: (x: number) => x ? `${x}` : null }]\n", ""),
		"rows.ts":   build("export const rows = [\n", "  { id: 1, name: \"Ada\", tags: [\"a\", \"b\"], nested: { x: { y: [1, 2, 3] } } },\n", "]\n"),
		"text.ts":   build("export const text = \"\"", " + \""+strings.Repeat("a line of text ", 200)+"\"\n", ""),
		"data.json": build("[", "{\"id\":1,\"name\":\"Ada\"},", "0]"),
		"pick.ts":   "export function pick(n: number) {\n" + chain.String() + "return -1\n}\n",
	}
	out, err := h.Call(t.Context(), files, "index.ts", "size", nil, false, scripthost.Env{Limits: scripthost.Limits{Timeout: largeWait}})
	if err != nil || string(out) != "[true,true,true,2999]" {
		t.Fatalf("%s %v", out, err)
	}
	if ps, err := h.LintWithin(t.Context(), files, largeWait); err != nil || len(ps) != 0 {
		t.Fatalf("%+v %v", ps, err)
	}
}

const largeWait = 5 * time.Minute

func TestSlowHostCallEndsWithTheSession(t *testing.T) {
	t.Parallel()
	mods := map[string]scripthost.Module{"x": {"wait": {Call: func(ctx context.Context, _ []any) (any, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}}}
	src := scripthost.Files{"index.ts": `import { fn, x } from "popcan"; export const run = fn({}, () => { try { x.wait() } catch {} return "late" })`}
	out, err := runnertest.New(t).Call(t.Context(), src, "index.ts", "run", nil, false, scripthost.Env{Modules: mods, Limits: scripthost.Limits{Timeout: 300 * time.Millisecond}})
	if !errors.Is(err, scripthost.ErrTimeout) {
		t.Fatalf("%s %v", out, err)
	}
}

func TestAnalyzeHostileNesting(t *testing.T) {
	t.Parallel()
	h := runnertest.New(t)
	for _, src := range []string{fill("("), "export const a = " + fill("[")} {
		if _, err := h.Analyze(t.Context(), scripthost.Files{"index.ts": src}, scripthost.LintSpec{}); !errors.Is(err, scripthost.ErrTooLarge) && !errors.Is(err, scripthost.ErrCompile) && !errors.Is(err, scripthost.ErrScript) {
			t.Fatalf("hostile nesting: %v", err)
		}
	}
	ps, err := h.Analyze(t.Context(), scripthost.Files{"index.ts": `import { fn } from "popcan"; export const a = fn({}, () => eval("1"))`}, scripthost.LintSpec{})
	if err != nil || len(ps) != 1 {
		t.Fatalf("the next analysis after a crash: %+v %v", ps, err)
	}
}

func TestRunnerFailures(t *testing.T) {
	t.Parallel()
	src := scripthost.Files{"index.ts": "export const a = 1"}
	good := runnertest.Command(t)
	for name, cmd := range map[string][]string{
		"none": nil, "missing": {"/nonexistent/bun"}, "exits": {"/bin/sh", "-c", "exit 3"}, "garbage": {"/bin/sh", "-c", "echo garbage-garbage; cat"},
		"no runner": {good[0], good[1], "/nonexistent/runner.js"},
	} {
		t.Run(name, func(t *testing.T) {
			p := runner.NewPool(runner.Local{Command: cmd}, runner.Options{})
			defer p.Close()
			h := runner.New(p)
			if _, err := h.Describe(t.Context(), src, "index.ts", scripthost.Env{}); !errors.Is(err, scripthost.ErrUnavailable) || errors.Is(err, scripthost.ErrPanic) {
				t.Errorf("describe: %v", err)
			}
			if ps := h.Lint(t.Context(), src); len(ps) != 1 || ps[0].Severity != scripthost.SeverityError || ps[0].File != "index.ts" || !strings.Contains(ps[0].Message, "not checked") {
				t.Errorf("lint: %+v", ps)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := runnertest.New(t).Call(ctx, src, "index.ts", "a", nil, false, scripthost.Env{}); !errors.Is(err, scripthost.ErrTimeout) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestNoEnvironmentIsInherited(t *testing.T) {
	t.Setenv("POPCAN_TEST_VALUE", "visible")
	out := t.TempDir() + "/env"
	p := runner.NewPool(runner.Local{Command: []string{"/bin/sh", "-c", `/usr/bin/env > "$0"`, out}}, runner.Options{})
	defer p.Close()
	_, _ = p.Start(t.Context())
	b, err := os.ReadFile(out)
	if err != nil || strings.Contains(string(b), "POPCAN") || strings.Contains(string(b), "HOME=") {
		t.Fatalf("the supervisor's environment: %d bytes, %v", len(b), err)
	}

	src := scripthost.Files{"index.ts": `import { fn } from "popcan"; export const env = fn({}, () => Object.keys(process.env).filter((k) => !["BUN_JSC_useTailCalls", "DO_NOT_TRACK", "PATH", "TMPDIR", "TZ"].includes(k)))`}
	fresh := runner.NewPool(runner.Local{Command: runnertest.Command(t)}, runner.Options{})
	defer fresh.Close()
	if out, err := runner.New(fresh).Call(t.Context(), src, "index.ts", "env", nil, false, scripthost.Env{}); err != nil || string(out) != "[]" {
		t.Fatalf("a script sees %s, %v", out, err)
	}
}

func children(t *testing.T, of int) []int {
	t.Helper()
	ps := exec.Command("ps", "-A", "-o", "pid=,ppid=")
	b, err := ps.Output()
	if err != nil {
		t.Fatal(err)
	}
	var out []int
	for line := range strings.Lines(string(b)) {
		var pid, parent int
		if _, err := fmt.Sscan(line, &pid, &parent); err == nil && parent == of && pid != ps.Process.Pid {
			out = append(append(out, pid), children(t, pid)...)
		}
	}
	return out
}

func TestACancelledLintEndsItsProcess(t *testing.T) {
	const slack = 10 * time.Second
	p := runner.NewPool(runner.Local{Command: runnertest.Command(t)}, runner.Options{})
	defer p.Close()
	h := runner.New(p)
	before := children(t, os.Getpid())
	h.Lint(t.Context(), scripthost.Files{"a.ts": "export const a = 1"})
	mine := slices.DeleteFunc(children(t, os.Getpid()), func(pid int) bool { return slices.Contains(before, pid) })
	if len(mine) == 0 {
		t.Fatal("no supervisor")
	}
	supervisor := mine[0]
	runners := func(want int) []int {
		t.Helper()
		for until := time.Now().Add(slack); ; time.Sleep(20 * time.Millisecond) {
			got := children(t, supervisor)
			if len(got) == want {
				return got
			}
			if time.Now().After(until) {
				t.Fatalf("%d runners, want %d", len(got), want)
			}
		}
	}
	runners(0)

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { h.Lint(ctx, scripthost.Files{"a.ts": "const a=1;" + fill("a=1;")}); close(done) }()
	busy := runners(1)[0]
	time.Sleep(500 * time.Millisecond)
	if got := children(t, supervisor); !slices.Contains(got, busy) {
		t.Fatalf("the check is not running: %d, then %v", busy, got)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(slack):
		t.Fatal("a cancelled check went on")
	}
	runners(0)
}

func TestScriptsEndWithTheirParent(t *testing.T) {
	p := runner.NewPool(runner.Local{Command: runnertest.Command(t)}, runner.Options{})
	defer p.Close()
	before := children(t, os.Getpid())
	started, ended := make(chan struct{}), make(chan error, 1)
	src := scripthost.Files{"index.ts": `import { fn, x } from "popcan"; export const spin = fn({}, () => { x.started(); for (;;) {} })`}
	mods := map[string]scripthost.Module{"x": {"started": {Call: func(context.Context, []any) (any, error) { close(started); return nil, nil }}}}
	go func() {
		_, err := runner.New(p).Call(t.Context(), src, "index.ts", "spin", nil, false, scripthost.Env{Modules: mods})
		ended <- err
	}()
	<-started
	mine := slices.DeleteFunc(children(t, os.Getpid()), func(pid int) bool { return slices.Contains(before, pid) })
	if len(mine) < 2 {
		t.Fatalf("no supervisor with a runner under it: %v", mine)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-ended; !errors.Is(err, scripthost.ErrUnavailable) {
		t.Fatal(err)
	}
	for _, pid := range mine {
		for deadline := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("process %d outlived its parent", pid)
			}
		}
	}
}
