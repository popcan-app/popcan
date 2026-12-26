import { expect, test } from "bun:test"
import { t } from "../../i18n"
import { pagesToFind, parentOf, placeOf, SETTINGS_GROUPS, SETTINGS_PAGE_IDS, settingsPageOf } from "./map"
import { findSettings, SEARCH_ROWS } from "./search"

const pagesOfPeople = (apps: boolean) =>
  ["invited", "somebody", "people"].flatMap((q) => findSettings(q, apps ? ["apps"] : [])).map((f) => f.page)
const labels = (query: string) => findSettings(query).map((f) => f.label)

test("every page stands in the map or inside a page of the map", () => {
  for (const id of SETTINGS_PAGE_IDS) {
    const above = parentOf(id)
    expect([id, (placeOf(id).group === undefined) === (above !== undefined)]).toEqual([id, true])
    if (above) expect(placeOf(above).group).toBeDefined()
  }
  for (const group of SETTINGS_GROUPS) expect(SETTINGS_PAGE_IDS.some((id) => placeOf(id).group === group)).toBe(true)
  expect(settingsPageOf("agents", "models")).toBe("agents/models")
  for (const [tab, part] of [["agents", "x"], ["models"], [undefined, "models"]] as const)
    expect(settingsPageOf(tab, part)).toBeUndefined()
})

test("the search finds pages and rows by their name and by other words, the name first", () => {
  expect(labels("night work")[0]).toBe(t("settings.map.night.label"))
  expect(labels("time zone")[0]).toBe(t("settings.general.timeZone.label"))
  expect(labels("cloudflare")).toEqual([t("settings.map.cloudflare.label")])
  expect(labels("THEME")).toContain(t("settings.appearance.look.title"))
  expect(labels("violin")).toEqual([])
  expect(labels("  ")).toEqual([])
})

test("the pages of servers are found only while several are turned on", () => {
  expect(labels("add a server")).toEqual([])
  const found = findSettings("server", ["machines"]).map((f) => f.page)
  expect(found).toContain("servers")
  expect(found).toContain("servers/add")
  expect(found).not.toContain("servers/lost")
})

test("no row stands twice on one page", () => {
  const rows = SEARCH_ROWS.map((r) => `${r.page} ${r.label}`)
  expect(new Set(rows).size).toBe(rows.length)
})

test("pages for invited people are found only while server apps are on, and pages of one thing never", () => {
  expect(pagesOfPeople(false).filter((id) => id.startsWith("people"))).toEqual([])
  expect(new Set(pagesOfPeople(true).filter((id) => id.startsWith("people")))).toEqual(
    new Set(["people", "people/invite"]),
  )
  expect(pagesToFind([]).filter((id) => id.startsWith("people"))).toEqual([])
})
