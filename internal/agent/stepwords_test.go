package agent

import (
	"encoding/json"
	"testing"

	"github.com/popcan-app/popcan/internal/toolbox"
)

func TestAResumedRunIsNamedByItsFunction(t *testing.T) {
	t.Parallel()
	refs := Names{Run: func(id string) string { return map[string]string{"run_1": "shop#buy"}[id] }}
	for args, want := range map[string][2]string{
		`{"run":"run_1"}`: {"go on with a failed run of the function “shop#buy”", "Run: “run_1”"},
		`{"run":"run_2"}`: {"go on with a failed run", "Popcan does not know this run: “run_2”"},
	} {
		if does, body, ok := StepWords(toolbox.Tool{Name: "runs_resume"}, json.RawMessage(args), refs); !ok || does != want[0] || body != want[1] {
			t.Errorf("%s: %q %q", args, does, body)
		}
	}
}
