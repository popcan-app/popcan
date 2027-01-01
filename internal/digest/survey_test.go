package digest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/traffic"
)

func TestASurveyOfManyEndpointsFits(t *testing.T) {
	t.Parallel()
	var flows []traffic.Flow
	for i := range 40 {
		body := fmt.Sprintf(`{"items":[{"name":%q,"note":%q,"kind%d":1}]}`, strings.Repeat("n", 90), strings.Repeat("x", 90), i)
		flows = append(flows, flow(uint64(i+1), "GET", fmt.Sprintf("https://api.greenleaf.example/v2/part-%c%c", 'a'+i/26, 'a'+i%26), 200, body))
	}
	flows = append(flows, flow(99, "GET", "https://api.greenleaf.example/v2/part-aa", 500, `{"error":"later"}`))
	out, n := Survey(flows, 30, 4000)
	if n != 30 || len(out) > 4200 || !strings.Contains(out, "items: [1×") || !strings.Contains(out, "…+10 older endpoints") {
		t.Fatalf("%d endpoints, %d bytes\n%s", n, len(out), out)
	}
	if !strings.Contains(out, "part-aa ×2 · f99 f1 · 500,200 · ") || strings.Contains(out, "later") {
		t.Fatalf("an error hides the good answer:\n%s", out)
	}
	if out, n := Survey(nil, 30, 4000); out != "" || n != 0 {
		t.Fatal(out, n)
	}
}
