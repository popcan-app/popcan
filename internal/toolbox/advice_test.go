package toolbox_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
)

func TestAWidgetWhoseTapNeedsWordsIsAdvised(t *testing.T) {
	t.Parallel()
	e := setup(t, false)
	ctx := t.Context()
	src := `import { fn, s } from "popcan"
export const meta = { name: "Notes", description: "d" }
export const add = fn({ why: "Add a note", needs: [], params: s.object({ note: s.string(), tag: s.optional(s.string()) }) }, () => 1)
`
	if _, err := e.sk.Save(ctx, "notes", scripthost.Files{"index.ts": src}, "x", "Owner"); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{
		{"widget_define", `{"id":"notes","definition":{"title":"Notes","blocks":[{"type":"button","label":"Add","action":"notes#add"}]}}`},
		{"widget_preview", `{"id":"draft","definition":{"title":"Notes","blocks":[{"type":"button","label":"Add","action":"notes#add"}]}}`},
		{"widget_preview", `{"id":"notes"}`},
		{"widget_update", `{"id":"notes","blocks":[{"type":"button","label":"Add","action":"notes#add"}]}`},
	} {
		tool, args := c[0], c[1]
		res, err := e.box.Call(ctx, owner, tool, json.RawMessage(args))
		if err != nil {
			t.Fatal(tool, err)
		}
		var out struct {
			Advice []string `json:"advice"`
		}
		if err := json.Unmarshal([]byte(res.Text), &out); err != nil || len(out.Advice) != 1 || !strings.Contains(out.Advice[0], "notes#add needs note,") {
			t.Errorf("%s: %v %s", tool, err, res.Text)
		}
	}
	res, err := e.box.Call(ctx, owner, "widget_update", json.RawMessage(`{"id":"notes","blocks":[{"type":"button","label":"Add","action":"notes#add","fields":[{"kind":"text","name":"note","label":"Note"}]}]}`))
	if err != nil || strings.Contains(res.Text, "advice") {
		t.Fatalf("a button with the field was advised: %v %s", err, res.Text)
	}
}
