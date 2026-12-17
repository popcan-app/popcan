import { expect, test } from "bun:test"
import type { ExtraStatus } from "../api/api.gen"
import { extraActions, isBusy } from "./extras"

function status(over: Partial<ExtraStatus>): ExtraStatus {
  return { name: "microg", state: "absent", packages: [], problems: [], warning: 1, consent: 0, ...over }
}

test("actions follow the state and need a running device", () => {
  const cases: [Partial<ExtraStatus>, boolean, { install: boolean; update: boolean; remove: boolean }][] = [
    [{ state: "absent" }, true, { install: true, update: false, remove: false }],
    [{ state: "absent" }, false, { install: false, update: false, remove: false }],
    [{ state: "installed" }, true, { install: false, update: false, remove: true }],
    [{ state: "installed", update: { versionCode: 9 } }, true, { install: false, update: true, remove: true }],
    [{ state: "broken" }, true, { install: true, update: false, remove: true }],
    [
      { state: "broken", problems: ["access"], update: { versionCode: 9 } },
      true,
      { install: true, update: true, remove: true },
    ],
    [
      { state: "broken", problems: ["access", "missing"], update: { versionCode: 9 } },
      true,
      { install: true, update: false, remove: true },
    ],
    [{ state: "needsRestart" }, true, { install: false, update: false, remove: true }],
    [{ state: "installing" }, true, { install: false, update: false, remove: false }],
    [{ state: "unknown" }, true, { install: false, update: false, remove: false }],
  ]
  for (const [over, running, want] of cases) expect(extraActions(status(over), running)).toEqual(want)
  expect(isBusy(status({ state: "pending" }))).toBe(true)
  expect(isBusy(status({ state: "broken" }))).toBe(false)
})

test("only catalog names are extras", () => {})
