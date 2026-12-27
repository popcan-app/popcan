package agent

import (
	"encoding/json"
	"strings"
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

func TestARequestThroughTheBrowserIsAskedAboutOnItsOwn(t *testing.T) {
	t.Parallel()
	tool := toolbox.Tool{Name: "http_fetch", Scope: "net.fetch"}
	for args, want := range map[string][2]string{
		`{"url":"https://shop.example/a"}`:                                  {"read a page of “shop.example”", "agent:http_fetch"},
		`{"url":"https://shop.example/a","via":"server"}`:                   {"read a page of “shop.example”", "agent:http_fetch"},
		`{"url":"https://shop.example/a","via":"browser"}`:                  {"read a page of “shop.example” with your sign-in in the phone's browser", "agent:http_fetch via browser"},
		`{"url":"https://shop.example/a","via":"browser","session":"work"}`: {"read a page of “shop.example” with your sign-in in the phone's browser, session “work”", "agent:http_fetch via browser"},
		`{"url":"https://shop.example/a","via":"browser","method":"post"}`:  {"send a POST request to “shop.example” with your sign-in in the phone's browser", "agent:http_fetch via browser"},
	} {
		odd := strings.TrimSuffix(args, "}") + `,"args":1}`
		if key := grantOf(tool, json.RawMessage(odd)); key != want[1] {
			t.Errorf("%s: %q", odd, key)
		}
		does, _, ok := StepWords(tool, json.RawMessage(args), Names{})
		if key := grantOf(tool, json.RawMessage(args)); !ok || does != want[0] || key != want[1] {
			t.Errorf("%s: %q, %q", args, does, key)
		}
	}
}
