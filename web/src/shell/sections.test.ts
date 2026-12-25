import { expect, test } from "bun:test"
import { PINNED_KEY, pinnedSections, SECTIONS, sectionsIn, withPin } from "./sections"

const ids = (list: readonly { id: string }[]) => list.map((s) => s.id)

test("every section has one place and an address of its own", () => {
  expect(new Set(ids(SECTIONS)).size).toBe(SECTIONS.length)
  expect(new Set(SECTIONS.map((s) => s.path)).size).toBe(SECTIONS.length)
  expect(ids(sectionsIn("main"))).toEqual(["home", "inbox", "phone", "apps"])
  expect(ids(sectionsIn("phoneSetup"))).toEqual(["network", "backups"])
  expect(ids(sectionsIn("develop"))).toEqual(["skills", "agentdata", "data"])
  expect(ids(SECTIONS.filter((s) => s.pinned && s.placement !== "yours"))).toEqual([])
})

test("every section of Yours but Pages is pinned until the owner chooses", () => {
  expect(ids(sectionsIn("yours").filter((s) => !s.pinned))).toEqual(["pages"])
  expect(pinnedSections(undefined)).toEqual(pinnedSections({}))
  expect(ids(pinnedSections({ [PINNED_KEY]: "pages,mail,home,else" }))).toEqual(["mail", "pages"])
  expect(pinnedSections({ [PINNED_KEY]: "" })).toEqual([])
})

test("a pin is added and taken away in the order of the sections", () => {
  const all = withPin(undefined, "pages", true)
  expect(all).toBe(ids(sectionsIn("yours")).join(","))
  expect(withPin({ [PINNED_KEY]: "vault" }, "wallet", true)).toBe("wallet,vault")
  expect(withPin({ [PINNED_KEY]: "vault" }, "vault", false)).toBe("")
})

test("the server knows the same sections and the same default", async () => {
  const defs = await Bun.file(new URL("../../../internal/settings/defs.go", import.meta.url)).text()
  const preset = /Key: "panel\.pinned", Kind: String, Default: "([^"]*)"/.exec(defs)?.[1]
  expect(preset).toBe(ids(pinnedSections(undefined)).join(","))
  const known = (/var pinnable = \[\]string\{([^}]*)\}/.exec(defs)?.[1] ?? "").match(/\w+/g)
  expect([...(known ?? [])]).toEqual(ids(sectionsIn("yours")))
})
