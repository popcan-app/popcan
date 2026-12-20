import { expect, test } from "bun:test"
import { linkPath, pageQuery, panelPath } from "./links"

test("the nine pages of the panel open as before", () => {
  expect(linkPath("open:/wallet")).toBe("/wallet")
  expect(linkPath("open:/inbox")).toBe("/inbox")
  for (const bad of ["open:/home", "open:wallet", "open:/wallet/", "open:https://example.com", "/wallet", "wallet"])
    expect(linkPath(bad)).toBeUndefined()
})

test("a link opens a page of a module with sorted params", () => {
  expect(linkPath("open:page:scan-docs/scan")).toBe("/pages/scan-docs/scan")
  expect(linkPath("open:page:scan-docs/scan?mode=document")).toBe("/pages/scan-docs/scan?mode=document")
  expect(linkPath("open:page:a/p?a=1&b=x.y_z-2")).toBe("/pages/a/p?a=1&b=x.y_z-2")
  for (const bad of [
    "open:page:docs",
    "open:page:Docs/scan",
    "open:page:types/scan",
    "open:page:docs/scan/x",
    "open:page:docs/scan?",
    "open:page:docs/scan?mode",
    "open:page:docs/scan?b=1&a=2",
    "open:page:docs/scan?a=1&a=2",
    "open:page:docs/scan?mode=a%20b",
    "open:page:docs/scan?mode=a=b",
    "open:page:docs/scan?x=1?y=2",
    "open:page:https://example.com/x",
    `open:page:docs/scan?${Array.from({ length: 9 }, (_, i) => `${String.fromCharCode(97 + i)}=v`).join("&")}`,
  ])
    expect(linkPath(bad)).toBeUndefined()
})

test("params are put in the server's order and checked", () => {
  expect(pageQuery(new URLSearchParams("mode=qr&id=7"))).toBe("id=7&mode=qr")
  expect(pageQuery(new URLSearchParams(""))).toBe("")
  expect(pageQuery(new URLSearchParams("mode=a b"))).toBeUndefined()
  expect(pageQuery(new URLSearchParams("mode=a&mode=b"))).toBeUndefined()
  expect(pageQuery(new URLSearchParams("Mode=a"))).toBeUndefined()
})

test("only the panel's own paths are opened after a tap", () => {
  expect(panelPath("/wallet")).toBe(true)
  expect(panelPath("/pages/docs/scan?mode=qr")).toBe(true)
  expect(panelPath("/pages/docs/scan?mode=a b")).toBe(false)
  expect(panelPath("//example.com")).toBe(false)
  expect(panelPath("/pages/docs/../../x")).toBe(false)
})
