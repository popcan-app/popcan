package skills_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

const pageSkill = `import { checkpoint, devices, fn, http } from "popcan"
export const meta = { hosts: ["shop.example.com"] }
const needs = ["devices", "web", "net"]
export const page = fn({ why: "Page", needs }, () => devices.page(0, "text"))
export const ask = fn({ why: "Ask", needs }, () => http.fetch("https://shop.example.com/", { via: "browser" }))
export const tree = fn({ why: "Tree", needs }, () => devices.tree(0))
export const seen = fn({ why: "Seen", needs }, () => checkpoint("offer", { page: { text: "Ten percent" }, ui: { text: "Welcome Ann" } }))
export const lost = fn({ why: "Lost", needs }, () => checkpoint("offer", { ui: { text: "Welcome", gone: true }, timeoutMs: 1 }))
export const other = fn({ why: "Other", needs }, () => checkpoint("offer", { page: { text: "Bob" }, timeoutMs: 1 }))
`

func TestASkillGetsNoTextOfPagesTheOwnerHides(t *testing.T) {
	t.Parallel()
	hidden := false
	b := &askedBrowser{}
	e := newEnvWith(t, func(d *skills.Deps) {
		d.WebContent, d.ScreenText = b, func(context.Context) bool { return !hidden }
	})
	e.devices.SetTree(agenttools.UINode{Package: "com.example.app", Text: "Own text", Children: []agenttools.UINode{
		{Package: agenttools.Browser, Text: "Welcome Ann", Children: []agenttools.UINode{{Name: "Welcome Ann", Desc: "Welcome Ann"}}},
	}})
	if _, err := e.svc.Save(t.Context(), "shop", scripthost.Files{"index.ts": pageSkill}, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	secrets := []string{"Welcome Ann", "Promo", "signed in", "Ten percent off"}
	for _, hidden = range []bool{false, true} {
		for _, dry := range []bool{false, true} {
			for fn, works := range map[string]bool{"page": false, "ask": false, "tree": true, "seen": true, "lost": false, "other": false} {
				b.asked = nil
				var failed skills.Failure
				out, err := e.svc.Call(t.Context(), owner, "shop#"+fn, nil, skills.Hooks{DryRun: dry, Failed: func(f skills.Failure) { failed = f }})
				said := string(out) + fmt.Sprintf("%+v", failed)
				if err != nil {
					said += err.Error()
				}
				told := slices.ContainsFunc(secrets, func(s string) bool { return strings.Contains(said, s) })
				if told == hidden {
					t.Errorf("hidden=%v dry=%v %s: %s", hidden, dry, fn, said)
				}
				if !hidden {
					continue
				}
				if (err == nil) != works || len(b.asked) != 0 {
					t.Errorf("dry=%v %s: %v, asked %d times", dry, fn, err, len(b.asked))
				}
				if (fn == "page" || fn == "ask") && !strings.Contains(said, "does not let agents read screen text") {
					t.Errorf("dry=%v %s: %s", dry, fn, said)
				}
				if fn == "tree" && !strings.Contains(said, "Own text") {
					t.Errorf("dry=%v: %s", dry, said)
				}
			}
		}
	}
}
