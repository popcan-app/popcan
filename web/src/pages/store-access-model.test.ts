import { expect, test } from "bun:test"
import { accessChoices, accessFailed, accessOf, accessValue } from "./store-access-model"

const EMAIL = "somebody@gmail.com"

test("a choice goes to the server and back as the same one", () => {
  for (const a of [
    { mode: "none" },
    { mode: "anonymous" },
    { mode: "manual" },
    { mode: "microg", account: EMAIL },
  ] as const)
    expect(accessOf(accessValue(a))).toEqual(a)
  expect(accessOf("toString")).toEqual({ mode: "none" })
})

test("accounts of the phone are offered only while Google services are on", () => {
  const a = { mode: "anonymous", accounts: [EMAIL] } as const
  const values = (google: boolean) => accessChoices({ ...a, accounts: [...a.accounts] }, google).map((c) => c.value)
  expect(values(true)).toEqual(["anonymous", `microg:${EMAIL}`, "manual", "none"])
  expect(values(false)).toEqual(["anonymous", "manual", "none"])
  const gone = accessChoices({ mode: "microg", account: EMAIL, accounts: [] }, true)
  expect(gone.some((c) => c.value === `microg:${EMAIL}`)).toBe(true)
})

test("every way to fail has words, and an unknown code is named", () => {
  expect(accessFailed("consent_required")).not.toContain("consent_required")
  expect(accessFailed("toString")).toContain("toString")
})
