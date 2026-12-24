package runner_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
)

func bundler(t *testing.T) *runner.Host {
	t.Helper()
	h, ok := runnertest.New(t).(*runner.Host)
	if !ok {
		t.Fatal("the test engine is not a runner host")
	}
	return h
}

var goodPackage = map[string][]byte{
	"node_modules/good/package.json": []byte(`{"name":"good","version":"1.0.0","main":"i.js"}`),
	"node_modules/good/i.js":         []byte("exports.hi = (n) => 'hi ' + n\nexports.big = 42\n"),
}

func TestABundleIsImportedByTheModuleThatLocksIt(t *testing.T) {
	t.Parallel()
	h := bundler(t)
	code, err := h.Bundle(t.Context(), []string{"good"}, goodPackage)
	if err != nil {
		t.Fatal(err)
	}
	files := scripthost.Files{"index.ts": `import { fn } from "popcan"
import { hi, big } from "good"
export const run = fn({}, async () => [hi(1), big])
`}
	env := scripthost.Env{Limits: scripthost.Limits{Timeout: 10 * time.Second}, Packages: &scripthost.Packages{Imports: []string{"good"}, Code: code}}
	v, err := h.Call(t.Context(), files, "index.ts", "run", nil, false, env)
	if err != nil {
		t.Fatal(err)
	}
	var got []any
	if err := json.Unmarshal(v, &got); err != nil || len(got) != 2 || got[0] != "hi 1" || got[1] != float64(42) {
		t.Fatalf("got %s, %v", v, err)
	}
	env.Packages = nil
	if _, err := h.Call(t.Context(), files, "index.ts", "run", nil, false, env); !errors.Is(err, scripthost.ErrNotFound) {
		t.Fatalf("without the lock the import is refused, got %v", err)
	}
}

func TestABundleThatUsesAClosedModuleIsRefusedWithItsReason(t *testing.T) {
	t.Parallel()
	h := bundler(t)
	files := map[string][]byte{
		"node_modules/good/package.json": []byte(`{"main":"i.js"}`),
		"node_modules/good/i.js":         []byte("module.exports = require('child_process')"),
	}
	_, err := h.Bundle(t.Context(), []string{"good"}, files)
	if !errors.Is(err, runner.ErrBundle) || !strings.Contains(err.Error(), "which a package may not use") {
		t.Fatalf("got %v", err)
	}
	files["node_modules/good/i.js"] = []byte("module.exports = require('x\\x07\\ny')")
	_, err = h.Bundle(t.Context(), []string{"good"}, files)
	if !errors.Is(err, runner.ErrBundle) || strings.ContainsAny(err.Error(), "\x07\n") {
		t.Fatalf("control characters reach the text: %q", err)
	}
}

func TestAnEngineWithoutABundlerIsUnavailable(t *testing.T) {
	t.Parallel()
	pool := runner.NewPool(runner.Local{Command: runnertest.Command(t)}, runner.Options{})
	t.Cleanup(func() { _ = pool.Close() })
	h := runner.New(&countingStarter{Starter: pool})
	if _, err := h.Bundle(t.Context(), []string{"good"}, goodPackage); !errors.Is(err, scripthost.ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
}

func TestAPinNamedLikeAModuleOfBunIsRefusedAtBothEnds(t *testing.T) {
	t.Parallel()
	h := bundler(t)
	for _, name := range []string{"bun", "events", "buffer"} {
		files := map[string][]byte{
			"node_modules/" + name + "/package.json": []byte(`{"main":"i.js"}`),
			"node_modules/" + name + "/i.js":         []byte("exports.x = 1\n"),
		}
		if _, err := h.Bundle(t.Context(), []string{name}, files); !errors.Is(err, runner.ErrBundle) || !strings.Contains(err.Error(), "module of Node or Bun") {
			t.Fatalf("bundle %s: %v", name, err)
		}
		src := scripthost.Files{"index.ts": `import { fn } from "popcan"
import x from "` + name + `"
export const run = fn({}, async () => typeof x)
`}
		env := scripthost.Env{Limits: scripthost.Limits{Timeout: 10 * time.Second}, Packages: &scripthost.Packages{Imports: []string{name}, Code: "export default {}"}}
		_, err := h.Call(t.Context(), src, "index.ts", "run", nil, false, env)
		if err == nil || !strings.Contains(err.Error(), "module of Node or Bun") || errors.Is(err, scripthost.ErrPanic) {
			t.Fatalf("call %s: %v", name, err)
		}
	}
}
