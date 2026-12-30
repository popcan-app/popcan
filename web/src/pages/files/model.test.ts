import { expect, test } from "bun:test"
import { ApiError } from "../../api/request"
import { appChoices, appFilesHref, fromOf, profileOf, refusedBy, savedFile } from "./model"

const saved = {
  id: 1,
  path: "/Download/ticket.pdf",
  app: "com.example.shop",
  profile: 10,
  kind: "print" as const,
  name: "ticket.pdf",
  type: "application/pdf",
  size: 5,
  at: 7,
}

test("a saved file is a row with its folder in the address and its app as its page is addressed", () => {
  expect(savedFile(saved)).toMatchObject({
    id: "/Download/ticket.pdf",
    name: "ticket.pdf",
    kind: "pdf",
    modifiedAt: 7,
    from: { app: "com.example.shop@10", kind: "print" },
  })
  expect(fromOf({ ...saved, app: "", profile: 0 })).toEqual({ app: "", kind: "print" })
  expect(fromOf(undefined)).toBeUndefined()
})

const name = (app: string) => ({ a: "Zoo", b: "Bank" })[app] ?? app

test("the apps to choose from are named, in order and hold the chosen one", () => {
  expect(appChoices(["a", "b"], undefined, name).map((c) => c.name)).toEqual(["Bank", "Zoo"])
  expect(appChoices(["a"], "gone", name).map((c) => c.app)).toEqual(["gone", "a"])
  expect(appFilesHref("com.example.shop@10")).toBe("/files?app=com.example.shop%4010")
})

test("a copy of an app keeps its files in its own profile", () => {
  expect(profileOf("com.example.shop@10")).toBe(10)
  expect(profileOf("com.example.shop")).toBe(0)
  expect(profileOf(undefined)).toBe(0)
})

test("an app that is off is told apart from one that failed", () => {
  expect(refusedBy(new ApiError(409, "", [], { code: "state" }))).toEqual({ state: "off" })
  expect(refusedBy(new ApiError(500, ""))).toEqual({ state: "failed", why: undefined })
  expect(refusedBy(new ApiError(409, "", [], { code: "takes-none" })).why).toContain("no folder")
  expect(refusedBy(new TypeError("offline")).state).toBe("failed")
})
