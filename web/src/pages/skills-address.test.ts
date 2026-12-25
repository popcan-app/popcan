import { expect, test } from "bun:test"
import { match } from "../lib/router"
import { asksForNew, NEW_SKILL_PATH, skillFileOf, skillFilePath } from "./skills-address"

test("a file of a skill has an address that leads back to it", () => {
  for (const id of ["shop/index.ts", "shop/widgets/a b/view#1.tsx", "shop"]) {
    const m = match("/skills/*", skillFilePath(id))
    expect(skillFileOf(m?.params["*"])).toBe(id)
  }
  expect(skillFileOf(undefined)).toBeUndefined()
  expect(skillFileOf("Not A Skill/x")).toBeUndefined()
})

test("New skill is asked for in the address", () => {
  expect(asksForNew(match("/skills", NEW_SKILL_PATH)?.query ?? new URLSearchParams())).toBe(true)
  expect(asksForNew(new URLSearchParams("run=r1"))).toBe(false)
})
