package pages_test

import (
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/pagedef"
	"github.com/popcan-app/popcan/internal/pages"
	"github.com/popcan-app/popcan/internal/scripthost"
)

const cups = `import { definePage, useState, Text, Button } from "popcan/widgets"
export const meta = { name: "Cups" }
export const list = definePage({
  name: "list",
  title: "Cups",
  params: { id: "text" },
  render() {
    const [n, setN] = useState("n", 0)
    const [tab, setTab] = useState<"day" | "week">("tab", "day")
    return (
      <>
        <Text>{n + " a " + tab}</Text>
        <Button label="More" action={setN.step(1, { max: 2 })} />
        <Button label="Week" action={setTab("week")} />
      </>
    )
  },
})
`

func (e *env) cups(t *testing.T, src string) {
	t.Helper()
	if _, err := e.sk.Save(t.Context(), "cups", scripthost.Files{"index.tsx": src}, "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	rv, err := e.sk.Review(t.Context(), "cups")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.sk.ApproveAnyway(t.Context(), "cups", []string{"list"}, rv.Shown); err != nil {
		t.Fatal(err)
	}
	e.views.Flush(t.Context())
}

func (e *env) cupsPage(t *testing.T, params string) (string, map[string]string, pages.PageShown) {
	t.Helper()
	e.views.Flush(t.Context())
	p, err := e.Get(t.Context(), "cups", "list", params)
	if err != nil || p.Page == nil {
		t.Fatalf("%v %+v", err, p)
	}
	taps := map[string]string{}
	p.Page.Walk(func(b *pagedef.PageBlock) {
		if b.Tap != "" {
			taps[b.Label] = b.Tap
		}
	})
	return p.Page.Blocks[0].Text, taps, p
}

func TestAPressChangesAKeptValueAndRunsNothing(t *testing.T) {
	e := newEnv(t)
	e.cups(t, cups)
	press := func(in pages.PagePress, outcome, reason string) {
		t.Helper()
		if in.Key == "" {
			in.Key = e.key()
		}
		a, err := e.Press(t.Context(), "cups", "list", in)
		if err != nil || a.Outcome != outcome || a.Reason != reason || a.Run != "" {
			t.Fatalf("%+v %v", a, err)
		}
	}
	_, taps, _ := e.cupsPage(t, "")
	once := pages.PagePress{Action: taps["More"], Key: e.key()}
	press(once, "done", "")
	press(once, "done", "")
	press(pages.PagePress{Action: taps["Week"]}, "done", "")
	text, after, shown := e.cupsPage(t, "")
	if text != "1 a week" || after["More"] != taps["More"] || len(shown.Pressed) != 0 {
		t.Fatal(text, after, shown.Pressed)
	}
	other := once
	other.Params = "id=1"
	if _, err := e.Press(t.Context(), "cups", "list", other); err == nil {
		t.Fatal("a key was used for other params")
	}
	press(pages.PagePress{Action: taps["More"]}, "done", "")
	press(pages.PagePress{Action: taps["More"]}, "refused", "limit")
	press(pages.PagePress{Action: taps["More"], Fields: why}, "refused", "input")
	press(pages.PagePress{Action: taps["Week"]}, "done", "")
	if !e.views.WantPage(t.Context(), "cups", "list", "id=1") {
		t.Fatal("not wanted")
	}
	if text, _, _ := e.cupsPage(t, "id=1"); text != "0 a day" {
		t.Fatal("params share their values", text)
	}
	press(pages.PagePress{Action: taps["Week"], Params: "id=1"}, "done", "")
	if text, _, _ := e.cupsPage(t, "id=1"); text != "0 a week" {
		t.Fatal(text)
	}
	if text, _, _ := e.cupsPage(t, ""); text != "2 a week" {
		t.Fatal(text)
	}
	e.cups(t, strings.Replace(strings.Replace(cups, `useState("n", 0)`, `useState("n", false)`, 1), "setN.step(1, { max: 2 })", "setN.toggle()", 1))
	if text, _, _ := e.cupsPage(t, ""); text != "false a week" {
		t.Fatal(text)
	}
	press(pages.PagePress{Action: taps["More"]}, "stale", "changed")
	if len(e.f.runs) != 0 || len(e.f.asked) != 0 || len(e.f.chats) != 0 {
		t.Fatal(e.f)
	}
}
