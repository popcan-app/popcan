import { expect, test } from "bun:test"
import { memberPlace, openPath } from "./paths"

const HASH = "a".repeat(43)

test("only the addresses of invited people leave the panel", () => {
  for (const panel of ["/", "/apps", "/settings/people", "/my-apps/x", "/invite/x", "/open", "/open/a/b"])
    expect(memberPlace(panel)).toBeUndefined()
  expect(memberPlace("/my-apps")).toEqual({ at: "home" })
  expect(memberPlace("/my-apps/account")).toEqual({ at: "account" })
  expect(memberPlace("/invite")).toEqual({ at: "invite" })
})

test("an app is opened only with a hash of the right shape", () => {
  expect(memberPlace(`/open/notes?n=${HASH}`)).toEqual({ at: "open", app: "notes", nonce: HASH })
  for (const bad of ["", "?n=", "?n=short", `?n=${HASH}%2F`, `?x=${HASH}`, `?n=${"a".repeat(65)}`])
    expect(memberPlace(`/open/notes${bad}`)).toEqual({ at: "open", app: "notes", nonce: "" })
})

test("a page of an app is named by its program and by nothing else", () => {
  expect(memberPlace("/open/films?page=shows")).toEqual({ at: "open", app: "films", nonce: "", page: "shows" })
  for (const bad of ["", "A", "a%2Fb", "-a", "a".repeat(64)])
    expect(memberPlace(`/open/films?page=${bad}`)).toEqual({ at: "open", app: "films", nonce: "" })
})

test("who signs in alone says so in the address", () => {
  expect(memberPlace(openPath("notes", "self"))).toEqual({ at: "open", app: "notes", nonce: "", said: "self" })
  expect(memberPlace(openPath("notes"))).toEqual({ at: "open", app: "notes", nonce: "" })
})
