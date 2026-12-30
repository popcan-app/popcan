import { expect, test } from "bun:test"
import { memberPlace } from "./paths"

const HASH = "a".repeat(43)

test("only the addresses of invited people leave the panel", () => {
  for (const panel of ["/", "/apps", "/settings/people", "/my-apps/x", "/invite/x", "/open", "/open/a/b"])
    expect(memberPlace(panel)).toBeUndefined()
  expect(memberPlace("/my-apps")).toEqual({ at: "home" })
  expect(memberPlace("/my-apps/account")).toEqual({ at: "account" })
  expect(memberPlace("/invite")).toEqual({ at: "invite" })
})

test("an app is opened only with a hash of the right shape", () => {
  expect(memberPlace(`/open/notes?n=${HASH}`)).toEqual({ at: "open", app: "notes", nonce: HASH, self: false })
  for (const bad of ["", "?n=", "?n=short", `?n=${HASH}%2F`, `?x=${HASH}`, `?n=${"a".repeat(65)}`])
    expect(memberPlace(`/open/notes${bad}`)).toEqual({ at: "open", app: "notes", nonce: "", self: false })
})
