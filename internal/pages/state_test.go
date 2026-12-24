package pages_test

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/agenttools/fake"
	"github.com/popcan-app/popcan/internal/pagedef"
	"github.com/popcan-app/popcan/internal/pages"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/toolbox"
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

func TestAValueWaitsForTheApprovalOfTheNewCode(t *testing.T) {
	e := newEnv(t)
	e.cups(t, cups)
	_, taps, _ := e.cupsPage(t, "")
	next := strings.Replace(cups, `" a "`, `" the "`, 1)
	if _, err := e.sk.Save(t.Context(), "cups", scripthost.Files{"index.tsx": next}, "x", "Agent"); err != nil {
		t.Fatal(err)
	}
	in := pages.PagePress{Action: taps["More"], Key: e.key()}
	if a, err := e.Press(t.Context(), "cups", "list", in); err != nil || a.Outcome != "refused" || a.Reason != "not_approved" {
		t.Fatalf("%+v %v", a, err)
	}
	e.cups(t, next)
	if text, _, _ := e.cupsPage(t, ""); text != "0 the day" {
		t.Fatal(text)
	}
	if a, err := e.Press(t.Context(), "cups", "list", in); err != nil || a.Outcome != "done" || a.Repeated {
		t.Fatalf("a refused press was kept: %+v %v", a, err)
	}
}

func TestChangedValuesDoNotHideARunningAction(t *testing.T) {
	e := newEnv(t)
	src := strings.Replace(cups, `import { definePage`, `import { action } from "popcan"
import { definePage`, 1)
	src = strings.Replace(src, "export const list", `export const send = action({ why: "Send", mutates: false }, () => 1)
export const list`, 1)
	src = strings.Replace(src, `setN.step(1, { max: 2 })`, `setN.step(1)`, 1)
	src = strings.Replace(src, `<Button label="Week"`, `<Button label="Send" action={send} />
        <Button label="Week"`, 1)
	e.cups(t, src)
	_, taps, _ := e.cupsPage(t, "")
	press := func(label string) {
		t.Helper()
		in := pages.PagePress{Action: taps[label], Key: "press-" + strings.Repeat("0", 10) + strconv.Itoa(e.n)}
		e.n++
		if a, err := e.Press(t.Context(), "cups", "list", in); err != nil || a.Outcome == "refused" || a.Outcome == "stale" {
			t.Fatalf("%s: %+v %v", label, a, err)
		}
	}
	press("Send")
	for range 201 {
		press("More")
	}
	if _, _, p := e.cupsPage(t, ""); len(p.Pressed) != 1 || p.Pressed[taps["Send"]].Status != "started" {
		t.Fatalf("%+v", p.Pressed)
	}
}

func TestOnlyTheOwnersCardChangesAValue(t *testing.T) {
	e := newEnv(t)
	e.cups(t, cups)
	_, taps, _ := e.cupsPage(t, "")
	box, err := toolbox.Default(toolbox.Deps{Devices: fake.New(), Pages: e.Service})
	if err != nil {
		t.Fatal(err)
	}
	token := toolbox.Caller{Kind: "token", ID: "a", Can: func(string) bool { return true }}
	lite, client := token, token
	lite.Lite, client.Client = true, "cl_1"
	args, _ := json.Marshal(map[string]string{"skill": "cups", "page": "list", "action": taps["More"], "key": e.key()})
	for _, c := range []struct {
		by  toolbox.Caller
		err error
	}{{token, toolbox.ErrOwnerPresses}, {lite, toolbox.ErrUnknownTool}, {client, toolbox.ErrUnknownTool}} {
		if _, err := box.Call(t.Context(), c.by, "page_press", args); !errors.Is(err, c.err) {
			t.Errorf("%+v: %v", c.by, err)
		}
	}
	if text, _, _ := e.cupsPage(t, ""); text != "0 a day" {
		t.Fatal(text)
	}
	if _, err := box.Call(t.Context(), toolbox.Caller{Kind: "owner", ID: "owner"}, "page_press", args); err != nil {
		t.Fatal(err)
	}
	if text, _, _ := e.cupsPage(t, ""); text != "1 a day" {
		t.Fatal(text)
	}
}
