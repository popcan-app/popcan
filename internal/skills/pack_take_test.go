package skills_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/slots"
	"github.com/popcan-app/popcan/internal/takes"
	"github.com/popcan-app/popcan/internal/trace"
	"github.com/popcan-app/popcan/internal/work"
)

var orders = scripthost.Files{
	"index.ts": `import { fn, notify, kv, step, devices } from "popcan"
import { settings } from "./settings"
export const meta = { name: "Orders", needs: ["notify", "kv", "devices.control"] }
export const order = fn({ why: "Order", needs: ["notify", "kv"], risk: ["pays"], mutates: true }, () => {
  const seen = kv.get("seen")
  kv.set("seen", true)
  notify.send(settings.get("shop"), seen ? "again" : "first")
  return { shop: settings.get("shop"), days: settings.get("days") }
})
export const pay = fn({ why: "Pay", needs: ["devices.control"], risk: ["pays"], mutates: true }, () => step("press Pay", () => { devices.tap({ text: "Pay" }); return 1 }))
export const fails = fn({ why: "Fail", mutates: true }, () => { throw new Error("no") })
`,
	"settings.ts": `import { defineSettings } from "popcan"
export const settings = defineSettings({ shop: { label: "Shop", default: "Maple" }, days: { label: "Days", default: 3 } })
`,
}

func TestATakeOfARun(t *testing.T) {
	t.Parallel()
	var traces *trace.Store
	e := newEnvWith(t, func(d *skills.Deps) {
		st := newStore(t)
		t.Cleanup(func() { _ = st.Close() })
		traces = trace.New(st.Q, t.TempDir(), clock)
		d.Traces = traces
		d.Notify = func(context.Context, string, string, string) error { return nil }
	})
	ctx := t.Context()
	if _, err := e.svc.Save(ctx, "orders", orders, "Start", "Owner"); err != nil {
		t.Fatal(err)
	}
	approveAll(t, e.svc, "orders")
	if err := e.svc.SetSettings(ctx, "orders", map[string]any{"shop": "Birch"}); err != nil {
		t.Fatal(err)
	}
	works := work.New(work.Options{Slots: slots.NewManager(nil, time.Now)})
	run := func(fn, id string, h skills.Hooks) (takes.Take, json.RawMessage, error) {
		t.Helper()
		w, err := works.Begin(work.KindRun, "owner:", "run", 0)
		if err != nil {
			t.Fatal(err)
		}
		defer works.End(w)
		h.RunID = id
		out, _ := e.svc.Call(work.With(ctx, w), owner, "orders#"+fn, nil, h)
		take, err := e.svc.Take(ctx, w.ID, id)
		return take, out, err
	}
	if _, _, err := run("order", "run_1", skills.Hooks{}); !errors.Is(err, skills.ErrInvalid) {
		t.Fatal("a run on real data made a take", err)
	}
	if _, _, err := run("fails", "run_2", skills.Hooks{Scratch: true}); !errors.Is(err, skills.ErrInvalid) {
		t.Fatal("a failed run made a take", err)
	}
	take, out, err := run("order", "run_3", skills.Hooks{Scratch: true})
	if err != nil {
		t.Fatal(err)
	}
	if string(take.Settings) != `{"shop":"Birch"}` || len(take.Calls) != 1 || take.Calls[0].Name != "notify.send" || string(take.Calls[0].Args) != `["Birch","first"]` {
		t.Fatalf("%s %+v", take.Settings, take.Calls)
	}
	if res, back := e.svc.PlayTake(ctx, orders, take, takes.Follow); !res.OK || string(back.Returns) != string(out) {
		t.Fatalf("%+v %s %s", res, back.Returns, out)
	}
	take, _, err = run("pay", "run_4", skills.Hooks{Scratch: true, DryRun: true})
	if err != nil || take.StoppedBefore != "devices.tap" || len(take.Returns) > 0 {
		t.Fatalf("%v %+v", err, take)
	}
	if res, _ := e.svc.PlayTake(ctx, orders, take, takes.Loose); !res.OK {
		t.Fatalf("%+v", res)
	}
	if _, err := e.svc.Take(ctx, "wrk_none", "run_9"); !errors.Is(err, skills.ErrNotFound) {
		t.Fatal(err)
	}
}
