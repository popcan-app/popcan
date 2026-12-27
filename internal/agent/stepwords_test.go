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
	const read, change = "“Always” counts only for reading pages of “shop.co.uk” and its subdomains with ", "“Always” counts only for requests that can change something at “shop.co.uk” and its subdomains with "
	for args, want := range map[string][3]string{
		`{"url":"https://a.shop.co.uk/a"}`:                                       {"read a page of “a.shop.co.uk”", "agent:http_fetch", ""},
		`{"url":"https://a.shop.co.uk/a","via":"server"}`:                        {"read a page of “a.shop.co.uk”", "agent:http_fetch", ""},
		`{"url":"https://a.shop.co.uk/a","via":"browser"}`:                       {"read a page of “a.shop.co.uk” with your sign-in in the phone's browser", "agent:http_fetch via browser to read shop.co.uk", read + "your normal sign-in."},
		`{"url":"https://B.Shop.co.uk./b","via":"browser","method":"head"}`:      {"read a page of “B.Shop.co.uk.” with your sign-in in the phone's browser", "agent:http_fetch via browser to read shop.co.uk", read + "your normal sign-in."},
		`{"url":"https://a.shop.co.uk/a","via":"browser","session":"work"}`:      {"read a page of “a.shop.co.uk” with your sign-in in the phone's browser, session “work”", "agent:http_fetch via browser to read shop.co.uk in session work", read + "the session “work”."},
		`{"url":"https://a.shop.co.uk/a","via":"browser","method":"post"}`:       {"send a POST request to “a.shop.co.uk” with your sign-in in the phone's browser", "agent:http_fetch via browser to change shop.co.uk", change + "your normal sign-in."},
		`{"url":"https://a.shop.co.uk/a","via":"browser","method":"DELETE"}`:     {"send a DELETE request to “a.shop.co.uk” with your sign-in in the phone's browser", "agent:http_fetch via browser to change shop.co.uk", change + "your normal sign-in."},
		`{"url":"https://93.184.216.34/","via":"browser"}`:                       {"read a page of “93.184.216.34” with your sign-in in the phone's browser", "", ""},
		`{"url":"https://co.uk/a","via":"browser"}`:                              {"read a page of “co.uk” with your sign-in in the phone's browser", "", ""},
		`{"url":"https://` + strings.Repeat("a", 180) + `.uk/","via":"browser"}`: {"", "", ""},
	} {
		odd := strings.TrimSuffix(args, "}") + `,"args":1}`
		for _, a := range []string{args, odd} {
			if key, covers := grantOf(tool, json.RawMessage(a)); key != want[1] || covers != want[2] {
				t.Errorf("%s: %q, %q", a, key, covers)
			}
		}
		if does, _, ok := StepWords(tool, json.RawMessage(args), Names{}); want[0] != "" && (!ok || does != want[0]) {
			t.Errorf("%s: %q", args, does)
		}
	}
	if key, _ := grantOf(tool, json.RawMessage(`{"url":1,"via":"browser"}`)); key != "" {
		t.Error(key)
	}
}
