import { expect, test } from "bun:test"
import openapi from "../api/openapi.json"
import {
  modeOf,
  pageOfMode,
  PINNED_KEY,
  pinnedSections,
  pinsToKeep,
  SECTIONS,
  sectionsIn,
  sectionThere,
} from "./sections"

const ids = (list: readonly { id: string }[]) => list.map((s) => s.id)

test("every section has one place and an address of its own", () => {
  expect(new Set(ids(SECTIONS)).size).toBe(SECTIONS.length)
  expect(new Set(SECTIONS.map((s) => s.path)).size).toBe(SECTIONS.length)
  expect(ids(sectionsIn("main"))).toEqual(["home", "inbox", "phone", "apps"])
  expect(ids(sectionsIn("phoneSetup"))).toEqual(["network", "backups"])
  expect(ids(sectionsIn("develop"))).toEqual(["skills", "agentdata", "data", "browsersessions"])
  expect(ids(SECTIONS.filter((s) => s.pinned && s.placement !== "yours"))).toEqual([])
})

test("every section of Yours but Pages is pinned until the owner chooses", () => {
  expect(ids(sectionsIn("yours").filter((s) => !s.pinned))).toEqual(["pages"])
  expect(pinnedSections(undefined)).toEqual(pinnedSections({}))
  expect(ids(pinnedSections({ [PINNED_KEY]: "pages,mail,home,else" }))).toEqual(["mail", "pages"])
  expect(pinnedSections({ [PINNED_KEY]: "" })).toEqual([])
})

test("Storage is there once the server has it, and its pin outlives a choice made before", () => {
  expect([undefined, {}, { storage: true }].map((s) => sectionThere("storage", s))).toEqual([false, false, true])
  expect(sectionThere("files", undefined)).toBe(true)
  expect(pinsToKeep(["mail"], {}, {})).toEqual(["mail", "storage"])
  expect(pinsToKeep(["mail"], { [PINNED_KEY]: "files" }, {})).toEqual(["mail"])
  expect(pinsToKeep(["mail"], {}, { storage: true })).toEqual(["mail"])
})

test("the mode follows the section, and the switch opens the last page of the other mode", () => {
  expect(ids(SECTIONS.filter((s) => modeOf(s.id) === "develop"))).toEqual([
    "skills",
    "agentdata",
    "data",
    "browsersessions",
  ])
  expect(pageOfMode("develop", null)).toBe("/skills")
  expect(pageOfMode("develop", "/skills/shop/index.ts")).toBe("/skills/shop/index.ts")
  expect(pageOfMode("develop", "/wallet")).toBe("/skills")
  expect(pageOfMode("everyday", "/tasks/t1?run=r1")).toBe("/tasks/t1?run=r1")
  for (const bad of ["//example.com", "https://example.com", "/nowhere", "/skills"])
    expect(pageOfMode("everyday", bad)).toBe("/")
})

test("the server can be told of every section that was opened but Help and Storage", () => {
  const known = openapi.components.schemas.StatsOpened.properties.section.enum
  expect([...known].toSorted()).toEqual(
    ids(SECTIONS)
      .filter((id) => id !== "help" && id !== "storage")
      .toSorted(),
  )
})

test("the server knows the same sections and the same default", async () => {
  const defs = await Bun.file(new URL("../../../internal/settings/defs.go", import.meta.url)).text()
  const preset = /Key: "panel\.pinned", Kind: String, Default: "([^"]*)"/.exec(defs)?.[1]
  expect(preset).toBe(ids(pinnedSections(undefined)).join(","))
  const known = (/var pinnable = \[\]string\{([^}]*)\}/.exec(defs)?.[1] ?? "").match(/\w+/g)
  expect([...(known ?? [])]).toEqual(ids(sectionsIn("yours")))
})
