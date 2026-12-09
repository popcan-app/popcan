import { expect, test } from "bun:test"
import type { DDNSStatus } from "../api/api.gen"
import { ApiError } from "../api/request"
import pending from "../i18n/pending/ddns.json"
import { addressKey, certErrorKey, claimProblem, claimReady, ddnsSummary, panelAddress } from "./ddns-model"

const base: DDNSStatus = {
  on: true,
  identity: true,
  names: ["abcdefghij"],
  name: "abcdefghij",
  host: "abcdefghij.cans.page",
  state: "active",
  mode: "ddns",
  addresses: [{ address: "1.2.3.4", state: "published" }],
  listening: true,
  listenFailed: false,
  certNotAfter: 1_900_000_000,
}

const has = (key: string) => key.replace(/^ddns\./, "") in pending

test("the summary names the first thing in the way", () => {
  const cases: [Partial<DDNSStatus>, string][] = [
    [{}, "ddns.status.active"],
    [{ on: false }, "ddns.status.off"],
    [{ identity: false }, "ddns.status.needsId"],
    [{ lastError: "busy" }, "ddns.status.busy"],
    [{ lastError: "address" }, "ddns.status.error.address"],
    [{ name: undefined, state: undefined }, "ddns.status.name"],
    [{ state: "held" }, "ddns.status.held"],
    [{ state: "parked" }, "ddns.status.parked"],
    [{ certNotAfter: undefined }, "ddns.status.certWait"],
    [{ certNotAfter: undefined, certError: "refused" }, "ddns.status.certError"],
    [{ listenFailed: true }, "ddns.status.listen"],
    [{ mode: "cert", addresses: [] }, "ddns.status.cert"],
    [{ addresses: [{ address: "1.2.3.4", state: "pending" }] }, "ddns.status.checking"],
    [{ addresses: [{ address: "1.2.3.4", state: "pending", reason: "budget" }] }, "ddns.status.checking"],
    [{ addresses: [{ address: "1.2.3.4", state: "withdrawn", reason: "unreachable" }] }, "ddns.status.withdrawn"],
  ]
  for (const [patch, want] of cases) {
    const got = ddnsSummary({ ...base, ...patch }).key
    expect(got).toBe(want)
    expect(has(got)).toBe(true)
  }
})

test("every code has a string and unknown codes fall back", () => {
  for (const lastError of ["frozen", "refused", "replay", "document", "unreachable", "failed", "new-code"])
    expect(has(ddnsSummary({ ...base, lastError: lastError as DDNSStatus["lastError"] }).key)).toBe(true)
  for (const code of ["directory", "dns", "storage", "unreachable", "refused", "new-code"])
    expect(has(certErrorKey(code) ?? "")).toBe(true)
  expect(certErrorKey(undefined)).toBeUndefined()
  for (const reason of [
    "unreachable",
    "misconfigured",
    "wrong-answer",
    "lease-expired",
    "replaced",
    "budget",
    "hold",
    "takedown",
    "mode",
  ] as const)
    expect(has(addressKey({ address: "1.2.3.4", state: "withdrawn", reason }))).toBe(true)
  for (const state of ["pending", "published", "withdrawn"] as const)
    expect(has(addressKey({ address: "1.2.3.4", state }))).toBe(true)
})

test("the panel address is only ever a name under cans.page with a certificate", () => {
  expect(panelAddress(base)).toBe("https://abcdefghij.cans.page")
  expect(panelAddress(undefined)).toBeUndefined()
  expect(panelAddress({ ...base, on: false })).toBeUndefined()
  expect(panelAddress({ ...base, certNotAfter: undefined })).toBeUndefined()
  expect(panelAddress({ ...base, host: "evil.example/abcdefghij.cans.page" })).toBeUndefined()
})

test("a claim needs a plausible name and voucher", () => {
  const voucher = "dm91Y2hlci0wMDAwMDAwMQ"
  expect(claimReady(" Kitchen ", voucher)).toBe(true)
  for (const n of ["", "ab", "-abc", "abc-", "a b c", "a".repeat(64)]) expect(claimReady(n, voucher)).toBe(false)
  expect(claimReady("kitchen", "short")).toBe(false)
  expect(claimReady("kitchen", `${voucher}!`)).toBe(false)
  expect(claimProblem(new ApiError(422, ""))).toBe("input")
  expect(claimProblem(new ApiError(503, ""))).toBe("busy")
  expect(claimProblem(new ApiError(502, ""))).toBe("other")
  expect(claimProblem(new Error("x"))).toBe("other")
})
