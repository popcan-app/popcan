package digest

import (
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/traffic"
)

var update = flag.Bool("update", false, "rewrite golden files")

func screen(pkg, title string, nodes ...agenttools.UINode) *agenttools.UINode {
	return &agenttools.UINode{Class: "display", Children: []agenttools.UINode{{Class: "window", Package: pkg, Text: title, Focused: true, Children: nodes}}}
}

func node(class, text, id string) agenttools.UINode {
	return agenttools.UINode{Class: "android.widget." + class, Text: text, Resource: id, Enabled: true}
}

func flow(id uint64, method, url string, status int, body string) traffic.Flow {
	return traffic.Flow{ID: id, Method: method, URL: url, Host: "api.greenleaf.example", Status: status, Decrypted: true, RespHead: map[string]string{"Content-Type": "application/json"}, RespBody: []byte(body), RespSize: int64(len(body))}
}

func TestReport(t *testing.T) {
	c := &Cursor{shapes: map[string]string{}}
	main := screen("com.greenleaf.example", "Greenleaf", node("TextView", "Home", ""), node("Button", "Promos", "com.greenleaf.example:id/promos"), node("ProgressBar", "", "loading"))
	var b strings.Builder
	b.WriteString(c.Report(Input{Settled: 640 * time.Millisecond, Display: 3, Work: "wk_7", Tree: main, Text: true, Traffic: true}, Brief))
	promos := screen("com.greenleaf.example", "Promos", node("TextView", "Home", ""), node("TextView", "Promos", "title"), node("Button", "Activate", "activate"))
	var flows []traffic.Flow
	flows = append(flows, flow(7, "GET", "https://api.greenleaf.example/v2/promos?page=1", 200, `{"items":[{"id":"pr_1","title":"Coffee","until":"2026-12-31"}],"next":null,"total":1}`))
	for i := range 3 {
		flows = append(flows, flow(uint64(8+i), "GET", fmt.Sprintf("https://api.greenleaf.example/v2/promos/%d", 100+i), 200, `{"id":"pr_1"}`))
	}
	flows = append(flows,
		traffic.Flow{ID: 11, Method: "GET", URL: "https://cdn.greenleaf.example/a.png", Host: "cdn.greenleaf.example", Decrypted: true, Status: 200, RespHead: map[string]string{"content-type": "image/png"}},
		traffic.Flow{ID: 12, Host: "metrics.example", Decrypted: false},
		flow(13, "POST", "https://api.greenleaf.example/v2/login", 200, `{"token":"abc","user":{"id":1}}`),
	)
	b.WriteString("\n----\n")
	b.WriteString(c.Report(Input{Settled: time.Second, Display: 3, Work: "wk_7", Tree: promos, Text: true, Traffic: true, Flows: flows}, Full))
	b.WriteString("\n----\n")
	b.WriteString(c.Report(Input{Settled: 400 * time.Millisecond, Display: 3, Work: "wk_7", Tree: promos, Text: false, Traffic: false, Flows: flows[:1]}, Brief))
	b.WriteString("\n----\n")
	b.WriteString(c.Report(Input{Display: 3, Work: "wk_7", Tree: promos, Text: true, Traffic: true, Flows: []traffic.Flow{flow(20, "GET", "https://api.greenleaf.example/v2/promos?page=2", 200, `{"items":[],"next":"c3","total":1}`)}}, Brief))
	got := b.String()
	if strings.Contains(got, "abc") {
		t.Fatal("token leaked")
	}
	if *update {
		_ = os.WriteFile("testdata/report.txt", []byte(got), 0o644)
	}
	want, _ := os.ReadFile("testdata/report.txt")
	if got != string(want) {
		t.Fatalf("golden mismatch; run go test -update\n%s", got)
	}
	if c.After() != 20 {
		t.Fatalf("cursor %d", c.After())
	}
	if c.Report(Input{Tree: promos}, None) != "" {
		t.Fatal("none reported")
	}
}

func randomTree(r *rand.Rand, depth int, budget *int) agenttools.UINode {
	n := node([]string{"TextView", "Button", "EditText", "FrameLayout"}[r.IntN(4)], strings.Repeat("wörd ", r.IntN(40)), fmt.Sprintf("id_%d", r.IntN(1000)))
	for range r.IntN(6) {
		if *budget--; *budget <= 0 || depth > 12 {
			break
		}
		n.Children = append(n.Children, randomTree(r, depth+1, budget))
	}
	return n
}

func TestBudget(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for range 200 {
		c := &Cursor{shapes: map[string]string{}}
		var flows []traffic.Flow
		for i := range r.IntN(MaxFlows) {
			body := fmt.Sprintf(`{"k%d":%q,"list":[%d]}`, r.IntN(100), strings.Repeat("x", r.IntN(500)), i)
			flows = append(flows, flow(uint64(i+1), "GET", fmt.Sprintf("https://h%d.example/%s/p%d?q%d=1", r.IntN(30), strings.Repeat("seg", r.IntN(30)), r.IntN(50), r.IntN(9)), 200, body))
		}
		for _, m := range []Mode{Brief, Full} {
			for range 2 {
				budget := 600
				tree := screen(strings.Repeat("pkg.", r.IntN(30)), strings.Repeat("title ", r.IntN(30)), randomTree(r, 0, &budget))
				out := c.Report(Input{Tree: tree, Text: true, Traffic: true, Flows: flows, Work: "wk_x"}, m)
				if len(out) > m.limits().max {
					t.Fatalf("%s report %d bytes", m, len(out))
				}
			}
		}
	}
}
