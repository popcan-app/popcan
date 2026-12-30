package toolbox

import (
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools/fetch"
)

func TestARefusedServerIsToldTheNextTry(t *testing.T) {
	t.Parallel()
	may := Caller{Kind: "owner"}
	for _, tc := range []struct {
		url    string
		status int
		c      Caller
		want   bool
	}{
		{"https://shop.example/", 403, may, true},
		{"https://shop.example/", 429, may, true},
		{"https://shop.example/", 503, may, true},
		{"https://shop.example/", 404, may, false},
		{"https://shop.example/", 200, may, false},
		{"http://shop.example/", 403, may, false},
		{"https://shop.example/", 403, Caller{Kind: "token", ID: "t", Can: func(s string) bool { return s == "net.fetch" }}, false},
	} {
		if got := nextTry(t.Context(), nil, fetch.Response{Status: tc.status, URL: tc.url}, tc.c); (got != "") != tc.want {
			t.Errorf("%s %d: %q", tc.url, tc.status, got)
		}
	}
	res, err := fetchResult(Caller{}, nil, fetch.Response{Status: 403, URL: "https://shop.example/", Body: "no", Encoding: "text", Hint: fetch.Hint(t.Context(), nil, 403)}, "", "", readWish{})
	if err != nil || !strings.Contains(res.Text, `via \"browser\"`) {
		t.Fatal(err, res.Text)
	}
}
