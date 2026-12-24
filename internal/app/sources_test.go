package app

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/home"
	"github.com/popcan-app/popcan/internal/repair"
	"github.com/popcan-app/popcan/internal/runs"
	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/sources"
	"github.com/popcan-app/popcan/internal/widgets"
)

const brokenModule = `import { defineWidget, source, useSource, Face } from "popcan/widgets"

export const meta = { name: "Broken" }

export const load = source({ every: "weekly" }, async () => {
  throw new Error("the list is gone")
})

export default defineWidget({
  title: "Broken",
  sizes: ["s"],
  render() {
    const { data } = useSource(load)
    return <Face layout="plain" big={data ? "1" : "-"} label="Items" />
  },
})
`

func waitUntil(t *testing.T, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(60 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatal("timed out: " + what)
}

func TestABrokenSourceIsRepairedOnlyWhileTheOverviewShowsIt(t *testing.T) {
	t.Parallel()
	e := newSignInEnv(t)
	ctx := t.Context()
	m := e.model()
	ag := &e.a.Agents
	if err := ag.Sources.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := ag.Skills.Save(ctx, "broken", scripthost.Files{"index.tsx": brokenModule}, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	e.approve("broken")
	var shown []widgets.Widget
	waitUntil(t, "the widget is drawn", func() bool {
		ag.Views.Touch("broken")
		ag.Views.Flush(ctx)
		shown, _ = ag.Widgets.List(ctx, "skill:broken")
		return len(shown) == 1
	})
	hide := func(hidden bool) {
		t.Helper()
		if err := e.a.Surfaces.Home.SetLayout(ctx, []home.HomeLayoutEntry{{ID: widgets.HomeSource + ":" + shown[0].ID, Hidden: hidden}}); err != nil {
			t.Fatal(err)
		}
	}
	const at = "/api/v1/skills/broken/sources"
	run := func() {
		t.Helper()
		waitUntil(t, "the source starts", func() bool {
			code, _ := e.ask(e.owner, http.MethodPost, at+"/load/run", "")
			return code == http.StatusOK
		})
	}
	ended := func(want int) {
		t.Helper()
		waitUntil(t, "the runs end", func() bool {
			l, err := ag.Runs.List(ctx, "broken", "", 50)
			n := 0
			for _, r := range l {
				if r.Status == runs.StatusFailed {
					n++
				}
			}
			return err == nil && n >= want
		})
	}
	hide(true)
	if e.a.moduleShown(ctx, "broken") {
		t.Fatal("a hidden widget counts as shown")
	}
	run()
	ended(1)
	time.Sleep(300 * time.Millisecond)
	if l, _ := ag.Repairs.List(ctx, "broken"); len(l) != 0 || m.last() != "" {
		t.Fatalf("a module nobody sees was repaired: %+v", l)
	}
	hide(false)
	if !e.a.moduleShown(ctx, "broken") {
		t.Fatal("a widget of the Overview does not count as shown")
	}
	run()
	var l []repair.RepairItem
	waitUntil(t, "the repair ends", func() bool {
		l, _ = ag.Repairs.List(ctx, "broken")
		return len(l) == 1 && l[0].Status == repair.StatusUnfixed
	})
	if l[0].Chat == "" || m.last() == "" {
		t.Fatalf("no agent was asked: %+v", l)
	}

	code, body := e.ask(e.owner, http.MethodGet, at, "")
	var list []sources.SourceStatus
	if err := json.Unmarshal([]byte(body), &list); code != http.StatusOK || err != nil || len(list) != 1 || list[0].State != sources.StateBroken || list[0].Reason != sources.ReasonCode || list[0].Every != "weekly" {
		t.Fatalf("%d %s", code, body)
	}
	_, token, err := e.a.Auth.CreateAPIToken(ctx, "Dev", []string{"*"})
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := e.ask(token, http.MethodPost, at+"/load/run", ""); code != http.StatusForbidden {
		t.Fatalf("a token ran a source: %d", code)
	}
	if code, _ := e.ask(e.owner, http.MethodPost, at+"/none/run", ""); code != http.StatusNotFound {
		t.Fatalf("an unknown source: %d", code)
	}
}
