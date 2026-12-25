import { expect, test } from "bun:test"
import { match } from "../lib/router"
import { asksForNew, NEW_SKILL_PATH } from "./skills-address"

test("New skill is asked for in the address", () => {
  expect(asksForNew(match("/skills", NEW_SKILL_PATH)?.query ?? new URLSearchParams())).toBe(true)
  expect(asksForNew(new URLSearchParams("other=1"))).toBe(false)
})
