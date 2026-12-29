package skills_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools"
	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
)

type countingShot struct {
	*fake.Devices
	shots atomic.Int32
}

func (d *countingShot) Screenshot(ctx context.Context, display int) (agenttools.Image, error) {
	d.shots.Add(1)
	return d.Devices.Screenshot(ctx, display)
}

const pageSkill = `import { checkpoint, devices, fn, http } from "popcan"
export const meta = { hosts: ["shop.example.com"] }
const needs = ["devices", "web", "net"]
export const page = fn({ why: "Page", needs }, () => devices.page(0, "text"))
export const ask = fn({ why: "Ask", needs }, () => http.fetch("https://shop.example.com/", { via: "browser" }))
export const shot = fn({ why: "Shot", needs }, () => devices.screenshot(0))
export const tree = fn({ why: "Tree", needs }, () => devices.tree(0))
export const seen = fn({ why: "Seen", needs }, () => checkpoint("offer", { page: { text: "Ten percent" }, ui: { text: "Welcome Ann" } }))
export const seenOwn = fn({ why: "SeenOwn", needs }, () => checkpoint("own", { ui: { resource: "com.example.app:id/own" } }))
export const lost = fn({ why: "Lost", needs }, () => checkpoint("offer", { ui: { text: "Welcome", gone: true }, timeoutMs: 1 }))
export const other = fn({ why: "Other", needs }, () => checkpoint("offer", { page: { text: "Bob" }, timeoutMs: 1 }))
`

func TestASkillGetsNoTextOfPagesTheOwnerHides(t *testing.T) {
	t.Parallel()
	hidden := false
	b := &askedBrowser{}
	dev := &countingShot{Devices: fake.New()}
	e := newEnvWith(t, func(d *skills.Deps) {
		d.Devices = dev
		d.WebContent, d.ScreenText = b, func(context.Context) bool { return !hidden }
	})
	dev.SetTree(agenttools.UINode{
		Package: "com.example.app", Resource: "com.example.app:id/own", Role: "button", Class: "android.widget.Button",
		Bounds: [4]int{1, 2, 3, 4}, Clickable: true, Checked: true, Focused: true, Enabled: true, Sensitive: true, Moving: true,
		Name: "Own name", Text: "Own text", Desc: "Own desc",
		Children: []agenttools.UINode{
			{Package: agenttools.Browser, Text: "Welcome Ann", Children: []agenttools.UINode{{Name: "Welcome Ann", Desc: "Welcome Ann"}}},
		},
	})
	if _, err := e.svc.Save(t.Context(), "shop", scripthost.Files{"index.ts": pageSkill}, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	secrets := []string{"Own name", "Own text", "Own desc", "Welcome Ann", "Promo", "signed in", "Ten percent off"}
	for _, hidden = range []bool{false, true} {
		for _, dry := range []bool{false, true} {
			for fn, works := range map[string]bool{"page": false, "ask": false, "shot": false, "tree": true, "seen": true, "seenOwn": true, "lost": false, "other": false} {
				b.asked = nil
				dev.shots.Store(0)
				var failed skills.Failure
				out, err := e.svc.Call(t.Context(), owner, "shop#"+fn, nil, skills.Hooks{DryRun: dry, Failed: func(f skills.Failure) { failed = f }})
				said := string(out) + fmt.Sprintf("%+v", failed)
				if err != nil {
					said += err.Error()
				}
				told := slices.ContainsFunc(secrets, func(s string) bool { return strings.Contains(said, s) })
				if told == hidden && fn != "shot" {
					t.Errorf("hidden=%v dry=%v %s: %s", hidden, dry, fn, said)
				}
				if !hidden {
					if fn == "shot" && (err != nil || dev.shots.Load() != 1) {
						t.Errorf("hidden=false dry=%v shot: %v, shots=%d", dry, err, dev.shots.Load())
					}
					continue
				}
				if (err == nil) != works || len(b.asked) != 0 || dev.shots.Load() != 0 {
					t.Errorf("dry=%v %s: %v, asked %d times, shots %d", dry, fn, err, len(b.asked), dev.shots.Load())
				}
				if fn == "page" || fn == "ask" || fn == "shot" {
					if !strings.Contains(said, "does not let agents read screen text") || failed.Class != skills.ClassLocal {
						t.Errorf("dry=%v %s: %s class=%q", dry, fn, said, failed.Class)
					}
				}
				if fn == "tree" {
					for _, keep := range []string{"com.example.app", "com.example.app:id/own", "button", "android.widget.Button", "[1,2,3,4]", `"clickable":true`, `"checked":true`, `"focused":true`, `"enabled":true`, `"sensitive":true`, `"moving":true`} {
						if !strings.Contains(said, keep) {
							t.Errorf("dry=%v tree lost %s: %s", dry, keep, said)
						}
					}
				}
			}
		}
	}
}
