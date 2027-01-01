package skills_test

import (
	"strings"
	"testing"

	"github.com/popcan-app/popcan/internal/scripthost"
)

const rewardsApp = "com.greenleaf.rewards"

// rewards is the skill of a shop's app as an agent wrote it: its test of a whole run has three lines and no list of apps.
func rewards(change map[string]string) scripthost.Files {
	files := scripthost.Files{
		"index.ts": `import type { Meta } from "popcan"
export const meta: Meta = { name: "Greenleaf rewards", app: "` + rewardsApp + `", hosts: ["api.greenleaf.example"] }
export { sync } from "./sync"`,
		"sync.ts": `import { checkpoint, devices, fn, step, traffic } from "popcan"

const app = "` + rewardsApp + `"

function openOffers() {
  devices.act(0, { text: "Offers", exact: true }, { kind: "click" })
}

export const sync = fn(
  { why: "Read the card", needs: ["devices", "devices.control", "traffic", "apps:` + rewardsApp + `"], mutates: true },
  () => {
    step("Open Greenleaf")
    devices.stop(app)
    checkpoint("Greenleaf is closed", { ui: { package: app, gone: true } })
    devices.launch(0, app)
    checkpoint("Greenleaf is open", { app })
    const { flow } = traffic.capture(() => devices.tap(0, 5, 5), { host: "api.greenleaf.example", path: "/v1/card", package: app })
    const card = traffic.json(flow) as { points: number }
    step("Read offers")
    openOffers()
    const { items } = traffic.replay(flow, { path: "/v1/offers" }) as { items: unknown[] }
    return { points: card.points, offers: items.length }
  },
)`,
		"sync.test.ts": `import { expect, test } from "popcan/test"
import { sync } from "./index"
test("a whole run", async () => {
  expect(await sync({})).toEqual({ points: 1240, offers: 1 })
})`,
		"fixtures/traffic.json": `[
  {"method": "GET", "url": "https://api.greenleaf.example/v1/card", "status": 200, "body": {"points": 1240}},
  {"method": "GET", "url": "https://api.greenleaf.example/v1/offers", "status": 200, "body": {"items": [{"id": "c1"}]}}
]`,
		"fixtures/ui.json": `{"bounds": [0, 0, 1080, 2400], "children": [
  {"text": "Welcome", "resource": "` + rewardsApp + `:id/title", "package": "` + rewardsApp + `", "bounds": [0, 0, 1080, 200]},
  {"text": "Offers", "clickable": true, "enabled": true, "bounds": [540, 2200, 1080, 2400]}
]}`,
	}
	for from, to := range change {
		for p, src := range files {
			files[p] = strings.ReplaceAll(src, from, to)
		}
	}
	return files
}

func oneOutcome(t *testing.T, files scripthost.Files) scripthost.TestOutcome {
	t.Helper()
	run := newEnv(t).svc.TestFiles(t.Context(), "com-greenleaf-rewards", files)
	if run.Error != "" || len(run.Results) != 1 {
		t.Fatalf("%+v", run)
	}
	t.Log(run.Results[0].Error)
	return run.Results[0]
}

func TestAWholeRunIsTestedInThreeLines(t *testing.T) {
	t.Parallel()
	plain := rewards(map[string]string{`, "package": "` + rewardsApp + `"`: ""})
	other := rewards(map[string]string{"devices.launch(0, app)": `devices.launch(0, "com.greenleaf.other"); devices.launch(0, app)`})
	other["fixtures/apps.json"] = `["com.greenleaf.other", { "package": "com.greenleaf.third", "label": "Third" }]`
	for name, files := range map[string]scripthost.Files{"a real recording": rewards(nil), "a screen without packages": plain, "another app in apps.json": other} {
		if o := oneOutcome(t, files); !o.OK {
			t.Errorf("%s: %s", name, o.Error)
		}
	}
}

func TestMissingFixturesAreNamed(t *testing.T) {
	t.Parallel()
	files := rewards(nil)
	delete(files, "fixtures/traffic.json")
	if o := oneOutcome(t, files); o.OK || !strings.Contains(o.Error, "fixtures/traffic.json is not there; skills_fixture with traffic") {
		t.Fatal(o.Error)
	}
	files["fixtures/traffic.json"] = "{}"
	if o := oneOutcome(t, files); o.OK || !strings.Contains(o.Error, "fixtures/traffic.json is not a list of") {
		t.Fatal(o.Error)
	}
}

func TestATestWithoutAScreenSaysSo(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		"":                       "fixtures/ui.json is not there; save in it what devices.tree() answers",
		`[{ "text": "Offers" }]`: "fixtures/ui.json is not one node",
		`{ "text": `:             "fixtures/ui.json is not one node",
		`{ "root": {} }`:         "fixtures/ui.json is not one node",
	} {
		files := rewards(nil)
		if files["fixtures/ui.json"] = raw; raw == "" {
			delete(files, "fixtures/ui.json")
		}
		o := oneOutcome(t, files)
		if o.OK || !strings.HasPrefix(o.Error, `devices.act: no node with text "Offers" (exact), for the screen is empty: `+want) || !strings.Contains(o.Error, "\nat sync.ts:6, from sync.ts:20") {
			t.Errorf("%s: %s", raw, o.Error)
		}
	}
}

func TestTheLineIsRightBelowTypesAndInAHelper(t *testing.T) {
	t.Parallel()
	files := rewards(nil)
	files["lib/cards.ts"] = `import { db } from "popcan"

type Card = {
  id: string
  points: number
}

enum Kind {
  Shop = "shop",
}

export function cards<T extends Card>(more: T[]): number {
  const kind: Kind = Kind.Shop
  return (
    db.query(kind, "select id from cards where code = 'hunter2'").rows as unknown[]
  ).length + more.length
}
`
	files["sync.ts"] = `import { fn } from "popcan"
import { cards } from "./lib/cards"

interface Out {
  n: number
}

export const sync = fn({ why: "Count", needs: ["db"] }, async (): Promise<Out> => {
  await Promise.resolve()
  return { n: cards([]) }
})
`
	const want = `db.query "shop": statement failed: SQL logic error: no such table: cards; make it first with db.table or db.migrate, a test file starts with empty databases
at lib/cards.ts:15, from sync.ts:10, sync.test.ts:4`
	if o := oneOutcome(t, files); o.OK || o.Error != want {
		t.Fatalf("got\n%s\nwant\n%s", o.Error, want)
	}
}

func TestAFailedTestSaysWhatAndWhere(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change map[string]string
		want   string
	}{
		"an app nobody named": {
			map[string]string{"devices.launch(0, app)": `devices.launch(0, "com.greenleaf.other")`},
			`devices.launch: the fake phone has no app "com.greenleaf.other"; its apps come from meta.app, meta.apps and the fixtures (fixtures/apps.json lists more), now ` + rewardsApp + `, com.android.settings
at sync.ts:15, from sync.test.ts:4
after step "Open Greenleaf" and checkpoint "Greenleaf is closed"`,
		},
		"an app to stop that is not there": {
			map[string]string{"devices.stop(app)": `devices.stop("com.greenleaf.typo")`},
			`devices.stop: the fake phone has no app "com.greenleaf.typo"; its apps come from meta.app, meta.apps and the fixtures (fixtures/apps.json lists more), now ` + rewardsApp + `, com.android.settings
at sync.ts:13, from sync.test.ts:4
after step "Open Greenleaf"`,
		},
		"a node that is not on the screen": {
			map[string]string{`text: "Offers"`: `text: "Atgal"`},
			`devices.act: no node with text "Atgal" (exact) on the recorded screen of ` + rewardsApp + ` (fixtures/ui.json); it has: "Welcome" title, "Offers"
at sync.ts:6, from sync.ts:20, sync.test.ts:4
after step "Read offers" and checkpoint "Greenleaf is open"`,
		},
		"a flow nobody recorded": {
			map[string]string{`"/v1/card", package`: `"/v2/card", package`},
			`traffic.wait: no recorded flow for host api.greenleaf.example, path /v2/card, package ` + rewardsApp + `; fixtures/traffic.json has: GET api.greenleaf.example/v1/card 200, GET api.greenleaf.example/v1/offers 200
at sync.ts:17, from sync.test.ts:4
after step "Open Greenleaf" and checkpoint "Greenleaf is open"`,
		},
		"a replay nobody recorded": {
			map[string]string{`{ path: "/v1/offers" }`: `{ path: "/v1/coupons", query: { token: "s3cret-value" } }`},
			`traffic.replay: no recorded flow for GET https://api.greenleaf.example/v1/coupons?token=redacted; fixtures/traffic.json has: GET api.greenleaf.example/v1/card 200, GET api.greenleaf.example/v1/offers 200
at sync.ts:21, from sync.test.ts:4
after step "Read offers" and checkpoint "Greenleaf is open"`,
		},
		"a checkpoint that does not hold": {
			map[string]string{`{ app })`: `{ ui: { text: "Kortele" } })`},
			`checkpoint "Greenleaf is open" failed: ui-timeout; expected {"text":"Kortele"}; the screen of ` + rewardsApp + ` has: "Welcome" title, "Offers"
at sync.ts:16, from sync.test.ts:4
after step "Open Greenleaf" and checkpoint "Greenleaf is closed"`,
		},
		"a plain mistake": {
			map[string]string{"points: 1240, offers: 1 })": "points: 1, offers: 1 })"},
			`expected {"points":1240,"offers":1} to equal {"points":1,"offers":1}
at sync.test.ts:4
after step "Read offers" and checkpoint "Greenleaf is open"`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if o := oneOutcome(t, rewards(c.change)); o.OK || o.Error != c.want {
				t.Fatalf("got\n%s\nwant\n%s", o.Error, c.want)
			}
		})
	}
}
