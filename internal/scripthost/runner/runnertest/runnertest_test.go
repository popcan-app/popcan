package runnertest_test

import (
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
)

func TestNewIsShared(t *testing.T) {
	a, b := runnertest.New(t), runnertest.New(t)
	if a != b {
		t.Fatal("each call starts its own supervisor")
	}
	src := scripthost.Files{"index.ts": `import { fn } from "popcan"; export const one = fn({}, () => 1)`}
	if out, err := a.Call(t.Context(), src, "index.ts", "one", nil, false, scripthost.Env{}); err != nil || string(out) != "1" {
		t.Fatal(string(out), err)
	}
}
