package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/scripthosttest"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "scripts" {
		if err := Serve(os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

func newHost(t *testing.T) *Host {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return New(Options{Command: []string{self, "scripts"}})
}

func TestSuite(t *testing.T) {
	scripthosttest.Run(t, func(t *testing.T) scripthost.Engine { return newHost(t) })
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
	h := newHost(t)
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
	const deep = `let a: any = []; for (let i = 0; i < 3e6; i++) a = [a];`
	cases := map[string]struct {
		body string
		err  error
	}{
		"eval":           {`return eval("(".repeat(3e6))`, scripthost.ErrScript},
		"function":       {`return new Function("(".repeat(3e6))`, scripthost.ErrScript},
		"flatten":        {deep + `return a.flat(Infinity).length`, scripthost.ErrTooLarge},
		"regexp":         {`return new RegExp("(".repeat(3e6) + ")".repeat(3e6)).source.length`, scripthost.ErrTooLarge},
		"uninterrupted":  {`return /(?=a)(a+)+$/.test("a".repeat(60) + "b")`, scripthost.ErrTimeout},
		"memory":         {`const a = []; for (;;) a.push(new Uint8Array(1 << 20).fill(1))`, scripthost.ErrTooLarge},
		"endless":        {`for (;;) {}`, scripthost.ErrTimeout},
		"parse":          {`return JSON.parse("[".repeat(3e6)).length`, scripthost.ErrScript},
		"oversized args": {`const s = "a".repeat(3 << 20); return x.echo(s, s, s, s, s, s, s, s, s, s, s, s)`, scripthost.ErrTooLarge},
	}
	mods := map[string]scripthost.Module{"x": {"echo": {Call: func(context.Context, []any) (any, error) { return 1, nil }}}}
	h := newHost(t)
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

func TestLintIsBounded(t *testing.T) {
	h := newHost(t)
	files := scripthost.Files{"a.json": "{" + fill(`"a":1,`) + `"a":1}`}
	start := time.Now()
	ps := h.Lint(t.Context(), files)
	if d := time.Since(start); d > MaxLintFile+5*time.Second {
		t.Errorf("one file took %v", d)
	}
	if len(ps) != 1 || ps[0].File != "a.json" || ps[0].Severity != scripthost.SeverityError || !strings.Contains(ps[0].Message, "too long") {
		t.Errorf("%+v", ps)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	start = time.Now()
	h.Lint(ctx, files)
	if d := time.Since(start); d > 4*time.Second {
		t.Errorf("a cancelled check went on for %v", d)
	}
	for i := range 20 {
		files[fmt.Sprintf("b%02d.json", i)] = files["a.json"]
	}
	start = time.Now()
	ps = h.Lint(t.Context(), files)
	if d := time.Since(start); d > MaxLint+5*time.Second {
		t.Errorf("one skill took %v", d)
	}
	if len(ps) == 0 || !strings.Contains(ps[len(ps)-1].Message, "were not checked") {
		t.Errorf("%+v", ps)
	}
}

func TestLargeFilesStillWork(t *testing.T) {
	h := newHost(t)
	limit := scripthost.DefaultLimits().MaxSourceBytes
	build := func(head, line, tail string) string {
		return head + strings.Repeat(line, (limit-len(head)-len(tail))/len(line)) + tail
	}
	var chain strings.Builder
	for i := range 4000 {
		fmt.Fprintf(&chain, "if (n === %d) return %d\n else ", i, i)
	}
	files := scripthost.Files{
		"index.ts": build(`import { fn } from "popcan"
import { rows } from "./rows"
import { text } from "./text"
import data from "./data.json"
import { pick } from "./pick"
export const size = fn({}, () => [rows.length > 1000, text.length > 1000, data.length > 1000, pick(3999)])
`, "void [1, 2, { a: (x: number) => x ? `${x}` : null }]\n", ""),
		"rows.ts":   build("export const rows = [\n", "  { id: 1, name: \"Ada\", tags: [\"a\", \"b\"], nested: { x: { y: [1, 2, 3] } } },\n", "]\n"),
		"text.ts":   build("export const text = \"\"", " + \""+strings.Repeat("a line of text ", 200)+"\"\n", ""),
		"data.json": build("[", "{\"id\":1,\"name\":\"Ada\"},", "0]"),
		"pick.ts":   "export function pick(n: number) {\n" + chain.String() + "return -1\n}\n",
	}
	out, err := h.Call(t.Context(), files, "index.ts", "size", nil, false, scripthost.Env{})
	if err != nil || string(out) != "[true,true,true,3999]" {
		t.Fatalf("%s %v", out, err)
	}
	if ps := h.Lint(t.Context(), files); len(ps) != 0 {
		t.Fatalf("%+v", ps)
	}
}

func TestWorkerFailures(t *testing.T) {
	src := scripthost.Files{"index.ts": "export const a = 1"}
	for name, cmd := range map[string][]string{"none": nil, "missing": {"/nonexistent/popcan"}, "exits": {"/bin/sh", "-c", "exit 3"}, "garbage": {"/bin/sh", "-c", "echo garbage; cat"}} {
		t.Run(name, func(t *testing.T) {
			h := New(Options{Command: cmd})
			if _, err := h.Describe(t.Context(), src, "index.ts", scripthost.Env{}); !errors.Is(err, scripthost.ErrPanic) {
				t.Errorf("describe: %v", err)
			}
			if ps := h.Lint(t.Context(), src); len(ps) != 1 || ps[0].Severity != scripthost.SeverityError {
				t.Errorf("lint: %+v", ps)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := newHost(t).Call(ctx, src, "index.ts", "a", nil, false, scripthost.Env{}); !errors.Is(err, scripthost.ErrTimeout) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestWorkerSeesNoEnvironment(t *testing.T) {
	t.Setenv("POPCAN_TEST_VALUE", "visible")
	h := New(Options{Command: []string{"/bin/sh", "-c", `[ -z "$POPCAN_TEST_VALUE" ] && echo "stack overflow" >&2; exit 1`}})
	if _, err := h.Describe(t.Context(), scripthost.Files{"index.ts": "1"}, "index.ts", scripthost.Env{}); !errors.Is(err, scripthost.ErrTooLarge) {
		t.Fatalf("the worker inherited the environment: %v", err)
	}
}

func TestSlowHostCallEndsWithTheSession(t *testing.T) {
	mods := map[string]scripthost.Module{"x": {"wait": {Call: func(ctx context.Context, _ []any) (any, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}}}}
	src := scripthost.Files{"index.ts": `import { fn, x } from "popcan"; export const run = fn({}, () => { try { x.wait() } catch {} return "late" })`}
	out, err := newHost(t).Call(t.Context(), src, "index.ts", "run", nil, false, scripthost.Env{Modules: mods, Limits: scripthost.Limits{Timeout: 300 * time.Millisecond}})
	if !errors.Is(err, scripthost.ErrTimeout) {
		t.Fatalf("%s %v", out, err)
	}
}

func TestServeEndsWithItsParent(t *testing.T) {
	in, w := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- Serve(in, io.Discard) }()
	src := map[string][]byte{"index.ts": []byte(`for (;;) {}`)}
	if err := writeFrame(w, fromParent{Request: &request{Op: opDescribe, Files: src, Entry: "index.ts", Limits: scripthost.Limits{Timeout: time.Second}}}); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the worker outlived its parent")
	}
}

func FuzzReadFrame(f *testing.F) {
	var b bytes.Buffer
	_ = writeFrame(&b, fromWorker{Kind: kindHost, Module: "x", Fn: "y", Args: []json.RawMessage{json.RawMessage("1")}})
	f.Add(b.Bytes())
	f.Add([]byte{0xff, 0xff, 0xff, 0xff})
	f.Add([]byte{0, 0, 0, 2, '{', '}'})
	f.Fuzz(func(_ *testing.T, data []byte) {
		var m fromWorker
		if readFrame(bytes.NewReader(data), &m) != nil {
			return
		}
		s := &session{lim: scripthost.DefaultLimits()}
		_, _ = s.answer(context.Background(), m)
		_ = s.resolve(m.Err)
	})
}

func TestAnalyzeHostileNestingEndsTheWorker(t *testing.T) {
	h := newHost(t)
	for _, src := range []string{fill("("), "export const a = " + fill("[")} {
		if _, err := h.Analyze(t.Context(), scripthost.Files{"index.ts": src}, scripthost.LintSpec{}); !errors.Is(err, scripthost.ErrTooLarge) {
			t.Fatalf("hostile nesting: %v", err)
		}
	}
	ps, err := h.Analyze(t.Context(), scripthost.Files{"index.ts": `import { fn } from "popcan"; export const a = fn({}, () => eval("1"))`}, scripthost.LintSpec{})
	if err != nil || len(ps) != 1 {
		t.Fatalf("the next analysis after a crash: %+v %v", ps, err)
	}
}
