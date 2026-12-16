package runner_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/scripthost/runner/runnertest"
)

func BenchmarkCall(b *testing.B) {
	e := runnertest.New(b)
	files := scripthost.Files{
		"index.ts":    "import { fn, s, http } from \"popcan\"\nimport { double } from \"./lib/math\"\nexport const add = fn({ why: \"Add\", params: s.object({ a: s.number() }), needs: [\"net\"] }, async ({ a }) => double(a) + (await http.fetch(\"https://example.com\")).status)\n",
		"lib/math.ts": "export const double = (n: number) => n * 2\n",
	}
	env := scripthost.Env{Granted: []string{"net"}, Modules: map[string]scripthost.Module{"http": {"fetch": {Need: "net", Call: func(context.Context, []any) (any, error) {
		return map[string]any{"status": 200}, nil
	}}}}}
	for b.Loop() {
		out, err := e.Call(b.Context(), files, "index.ts", "add", json.RawMessage(`{"a":2}`), false, env)
		if err != nil || string(out) != "204" {
			b.Fatalf("%s %v", out, err)
		}
	}
}
