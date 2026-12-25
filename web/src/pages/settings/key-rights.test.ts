import { expect, test } from "bun:test"
import { t } from "../../i18n"
import { FIRST_RIGHTS, rightKey, RIGHTS, USUAL, withRights } from "./key-rights"

test("every right stands in one area and has a name", () => {
  expect(new Set(RIGHTS).size).toBe(RIGHTS.length)
  expect(RIGHTS).toHaveLength(41)
  for (const r of RIGHTS) expect(t(rightKey(r)!)).not.toBe("")
  expect(rightKey("shop.everything")).toBeUndefined()
})

test("a usual right can bring two at once and takes both back", () => {
  const calendar = USUAL.find((u) => u.id === "calendar")!.rights
  const more = withRights(FIRST_RIGHTS, calendar, true)
  expect(more).toEqual(["calendar.read", "calendar.write", "skills.run", "agent.chat", "mcp.use"])
  expect(withRights(more, calendar, false).toSorted()).toEqual([...FIRST_RIGHTS].toSorted())
})
