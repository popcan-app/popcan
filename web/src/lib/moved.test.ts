import { expect, test } from "bun:test"
import { ROUTES } from "../routes"
import { movedTo } from "./moved"
import { match } from "./router"

test("the old Phone and Apps addresses lead to the Apps section", () => {
  expect(movedTo("/devices")).toBe("/apps/phone")
  expect(movedTo("/devices?display=3")).toBe("/apps?display=3")
  expect(movedTo("/devices?display=main")).toBe("/apps/phone")
  expect(movedTo("/devices/phone-1")).toBe("/apps/phone")
  expect(movedTo("/settings/apps")).toBe("/apps/phone/new-apps")
  expect(movedTo("/apps/phone/extras")).toBe("/apps/phone/services")
  expect(movedTo("/apps/com.example.notes?user=10")).toBe("/apps/com.example.notes@10")
  expect(movedTo("/apps/com.example.notes?user=0")).toBe("/apps/com.example.notes")
  expect(movedTo("/apps/com.example.notes?user=x")).toBe("/apps/com.example.notes")
})

test("new addresses stay and every target is a page", () => {
  for (const stays of [
    "/",
    "/apps",
    "/apps/phone",
    "/apps/phone/copies",
    "/settings",
    "/settings/access",
    "/apps/com.example.notes",
    "/apps-data?user=10",
    "/apps/phone?user=1",
  ])
    expect(movedTo(stays)).toBeUndefined()
  for (const old of [
    "/devices",
    "/devices?display=3",
    "/settings/apps",
    "/apps/phone/extras",
    "/apps/com.example.notes?user=10",
  ]) {
    const to = movedTo(old) ?? ""
    expect(movedTo(to)).toBeUndefined()
    expect(ROUTES.find((r) => match(r.path, to))?.section).toBe("apps")
  }
})
