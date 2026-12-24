import { expect, test } from "bun:test"
import type { LinkStatus } from "../api/api.gen"
import { ago, assetSrc, emptyReason, humanize, money, viewStatus } from "./link-model"

const sha = "a".repeat(64)

test("assetSrc accepts only the asset route with a lowercase sha256", () => {
  for (const [path, want] of [
    [`/api/v1/link/assets/${sha}`, `/api/v1/link/assets/${sha}`],
    [undefined, undefined],
    ["", undefined],
    [`/api/v1/link/assets/${"A".repeat(64)}`, undefined],
    [`/api/v1/link/assets/${sha}?x=1`, undefined],
    [`/api/v1/link/assets/${sha.slice(1)}`, undefined],
    [`https://evil.example/api/v1/link/assets/${sha}`, undefined],
    [`//evil.example/api/v1/link/assets/${sha}`, undefined],
    [`javascript:alert(1)//api/v1/link/assets/${sha}`, undefined],
    [`/api/v1/link/assets/../../settings/${sha}`, undefined],
    [`/api/v1/link/assets/${sha}\n`, undefined],
  ] as const)
    expect(assetSrc(path)).toBe(want)
})

test("viewStatus", () => {
  for (const [opts, want] of [
    [{ error: undefined, hasData: false, empty: false }, "loading"],
    [{ error: new Error("x"), hasData: false, empty: false }, "error"],
    [{ error: new Error("x"), hasData: true, empty: false }, "ready"],
    [{ error: undefined, hasData: true, empty: true }, "empty"],
  ] as const)
    expect(viewStatus(opts)).toBe(want)
})

const st = (over: Partial<LinkStatus>): LinkStatus => ({
  achievements: true,
  bundleVersion: 0,
  enabled: true,
  hosting: true,
  identity: false,
  news: true,
  pinned: true,
  ...over,
})

test("emptyReason", () => {
  expect(emptyReason(undefined)).toBe("waiting")
  expect(emptyReason(st({ pinned: false, lastError: "failed" }))).toBe("unpinned")
  expect(emptyReason(st({ lastError: "unreachable" }))).toBe("portal")
  expect(emptyReason(st({ lastError: "no-service" }))).toBe("no-service")
  expect(emptyReason(st({}))).toBe("waiting")
})

test("ago", () => {
  const now = 1_800_000_000_000
  for (const [secondsAgo, want] of [
    [0, "now"],
    [-30, "now"],
    [90, "1m ago"],
    [7200, "2h ago"],
    [3 * 86_400, "3d ago"],
  ] as const)
    expect(ago(now / 1000 - secondsAgo, now, "en")).toBe(want)
})

test("money", () => {
  expect(money(990, "EUR", "en")).toBe("€9.90")
  expect(money(1100, "USD", "en")).toBe("$11.00")
  expect(money(500, "not a currency", "en")).toBe("5.00 not a currency")
})

test("humanize", () => {
  for (const [slug, want] of [
    ["larchbox", "Larchbox"],
    ["pebble-compute", "Pebble compute"],
    ["lb_8", "Lb 8"],
    ["", ""],
    ["--", "--"],
  ] as const)
    expect(humanize(slug)).toBe(want)
})
