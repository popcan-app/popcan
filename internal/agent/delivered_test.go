package agent_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agent"
	"github.com/popcan-app/popcan/internal/agentcli/fake"
	"github.com/popcan-app/popcan/internal/agenttools"
)

func (x extEnv) longScreen() {
	n := agenttools.UINode{Class: "display"}
	for i := range 390 {
		n.Children = append(n.Children, agenttools.UINode{Class: "android.widget.TextView", Text: fmt.Sprintf("Row %d of the list", i), Bounds: [4]int{0, i, 100, i + 1}})
	}
	x.dev.SetTree(n)
}

func steps(v agent.ChatView) (out []agent.ChatToolCall) {
	for _, it := range v.Items {
		if it.Tool != nil {
			out = append(out, *it.Tool)
		}
	}
	return out
}

func TestALongAnswerReachesAnExternalAgentInParts(t *testing.T) {
	x := external(t)
	x.longScreen()
	next := regexp.MustCompile(`answer_more with id (\S+) and part (\d+)`)
	var seen strings.Builder
	x.script(func(c *fake.CLI) {
		c.Session("s1")
		text, failed := c.Use("device_ui_tree", `{}`)
		for range 40 {
			if failed || len(text) > fake.Answer {
				t.Errorf("%v, %d bytes", failed, len(text))
			}
			seen.WriteString(text)
			m := next.FindStringSubmatch(text)
			if m == nil {
				break
			}
			text, failed = c.Use("answer_more", fmt.Sprintf(`{"id":%q,"part":%s}`, m[1], m[2]))
		}
		c.End("done", 0)
	})
	v := x.send(t, x.chat(t).ID, "look")
	for i := range 390 {
		if !strings.Contains(seen.String(), fmt.Sprintf("Row %d of the list", i)) {
			t.Fatalf("row %d is missing", i)
		}
	}
	for _, s := range steps(v) {
		if s.Status != "ok" {
			t.Fatalf("%+v", s)
		}
	}
}

func TestAnAnswerThatWasNotPassedOnIsRecordedAsNotDelivered(t *testing.T) {
	for name, c := range map[string]struct {
		tells func(string) string
		want  string
	}{
		"empty":    {func(string) string { return "" }, "Not delivered: Popcan answered"},
		"replaced": {func(string) string { return "Output saved to /tmp/answer.txt" }, "Not delivered whole: Popcan answered"},
		"whole":    {func(s string) string { return "{\"output\": " + fmt.Sprintf("%q", s) + "}" }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			x := external(t)
			x.script(func(f *fake.CLI) {
				f.Session("s1")
				f.Tells = c.tells
				f.Use("device_ui_tree", `{}`)
				f.End("done", 0)
			})
			l := steps(x.send(t, x.chat(t).ID, "look"))
			if len(l) != 1 {
				t.Fatalf("%+v", l)
			}
			if c.want == "" {
				if l[0].Status != "ok" {
					t.Fatalf("%+v", l[0])
				}
				return
			}
			if l[0].Status != "error" || !strings.Contains(l[0].Output, c.want) {
				t.Fatalf("%+v", l[0])
			}
		})
	}
}
