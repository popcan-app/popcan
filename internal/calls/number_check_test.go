package calls

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestANumberIsCheckedBeforeTheCall(t *testing.T) {
	t.Parallel()
	e := setupHTTP(t)
	line := e.trunk(t, SipTrunkInput{}).Line
	for typed, want := range map[string]string{
		"112":              `"problem":"emergency"`,
		"+":                `"problem":"invalid"`,
		"+1 900 555 0133":  `"cost":"premium"`,
		"+49 180 5551234":  `"cost":"shared"`,
		"+881 6 5550 1234": `"cost":"satellite"`,
		"62266":            `"cost":"short"`,
	} {
		code, body := e.a.Do(http.MethodGet, "/api/v1/calls/number?line="+line+"&to="+url.QueryEscape(typed), "")
		if code != http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("%s: %d %s", typed, code, body)
		}
	}
	if code, body := e.a.Do(http.MethodGet, "/api/v1/calls/number?line="+line+"&to=%2B15550142", ""); code != http.StatusOK || strings.Contains(body, "problem") || strings.Contains(body, "cost") {
		t.Errorf("%d %s", code, body)
	}
	if code, _ := e.a.Do(http.MethodGet, "/api/v1/calls/number?line=tl_none&to=1", ""); code == http.StatusOK {
		t.Error("a line that is not there")
	}
}
