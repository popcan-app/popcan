import { expect, test } from "bun:test"
import type { ExtraCatalogEntry, ExtraStatus } from "../api/api.gen"
import { createRequest, extraActions, isBusy, isExtraName, type ExtraName } from "./extras"

const catalog: ExtraCatalogEntry[] = [
  {
    name: "microg",
    packages: ["com.google.android.gms"],
    repo: "https://example.org/repo",
    signer: "ab",
    indexSigner: "ba",
    system: true,
    warning: 3,
  },
  {
    name: "aurora",
    packages: ["com.aurora.store"],
    repo: "https://example.net/repo",
    signer: "cd",
    indexSigner: "cd",
    system: false,
    warning: 1,
  },
]

function status(over: Partial<ExtraStatus>): ExtraStatus {
  return { name: "microg", state: "absent", packages: [], problems: [], warning: 1, consent: 0, ...over }
}

test("a create request carries the current warning of every chosen extra, in catalog order", () => {
  const both = new Set<ExtraName>(["aurora", "microg"])
  expect(createRequest(new Set(), catalog, false)).toEqual({})
  expect(createRequest(both, catalog, false)).toBeUndefined()
  expect(createRequest(both, undefined, true)).toBeUndefined()
  expect(createRequest(both, catalog, true)).toEqual({
    extras: ["microg", "aurora"],
    consent: { microg: 3, aurora: 1 },
  })
  expect(createRequest(new Set<ExtraName>(["aurora"]), catalog.slice(0, 1), true)).toBeUndefined()
})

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

test("only catalog names are extras", () => {
  expect(isExtraName("microg")).toBe(true)
  expect(isExtraName("playstore")).toBe(false)
})
