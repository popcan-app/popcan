import { describe, expect, test } from "bun:test"
import type { DNSSettings } from "../../api/api.gen"
import { mergeApps } from "./directory"
import {
  addAllow,
  canSaveCustom,
  customRows,
  customServers,
  customMissing,
  dnsInput,
  editAllow,
  listDescription,
  listsPending,
  listsSummary,
  logDetail,
  MAX_ALLOW,
  pagedDomains,
  parseAllowList,
  protocolScope,
  resolverAddress,
  resolverInUse,
  resolverName,
  resolverTags,
  syncRows,
  validDomain,
  validServer,
  withDeviceResolver,
} from "./dns-model"

const settings: DNSSettings = {
  all: false,
  allow: ["example.com"],
  blocks: { ads: true, adult: false, malware: true },
  custom: [],
  devices: { d1: "quad9" },
  fallback: false,
  lists: [{ id: "ads", enabled: true, domains: 10, updatedAt: "2026-12-05T04:00:00Z" }],
  protocol: "doh",
  resolver: "adguard",
  version: 7,
}

describe("settings", () => {
  test("the PUT body drops the read-only lists and copies everything else", () => {
    const body = dnsInput(settings)
    expect(body).not.toHaveProperty("lists")
    expect(body.resolver).toBe("adguard")
    expect(body.version).toBe(7)
    body.allow.push("x.example")
    body.devices.d2 = "google"
    expect(settings.allow).toEqual(["example.com"])
    expect(settings.devices).toEqual({ d1: "quad9" })
  })

  test("per-device resolver: same as above removes the entry", () => {
    expect(withDeviceResolver({ d1: "quad9" }, "d1", "default")).toEqual({})
    expect(withDeviceResolver({ d1: "quad9" }, "d2", "google")).toEqual({ d1: "quad9", d2: "google" })
    expect(withDeviceResolver({ d1: "quad9" }, "d1", "")).toEqual({})
  })
})

describe("resolvers", () => {
  test("names, addresses and tags", () => {
    expect(resolverName({ id: "default", name: "Server default" })).toBe("Server default")
    expect(resolverName({ id: "custom", name: "x" })).toBe("Custom")
    expect(resolverName({ id: "quad9", name: "Quad9" })).toBe("Quad9")
    expect(resolverAddress({ id: "default", servers: [] })).toBe("From the server's network")
    expect(resolverAddress({ id: "custom", servers: [] })).toBe("Your own servers")
    expect(resolverAddress({ id: "x", servers: ["192.0.2.1", "192.0.2.2"] })).toBe("192.0.2.1 · 192.0.2.2")
    expect(resolverTags({ tags: ["fast", "no-logs", "unknown", "ads", "trackers", "malware"] })).toEqual([
      { text: "Fast", tone: "primary" },
      { text: "No logs", tone: "ok" },
      { text: "Blocks ads", tone: "agent" },
      { text: "Blocks trackers", tone: "agent" },
      { text: "Blocks malware", tone: "warn" },
    ])
  })
})

const at = (resolver: string, devices: Record<string, string> = {}) => protocolScope({ resolver, devices })

describe("the protocol", () => {
  test("is offered only where the resolver follows it", () => {
    expect(at("quad9")).toEqual({ applies: true, note: undefined })
    expect(at("default").applies).toBe(false)
    expect(at("default").note).toContain("server's network")
    expect(at("custom").applies).toBe(false)
    expect(at("custom").note).toContain("https://")
  })

  test("devices with their own resolver still follow it, and the note says only they do", () => {
    const s = at("default", { d1: "quad9" })
    expect(s.applies).toBe(true)
    expect(s.note).toContain("only")
    expect(at("custom", { d1: "default" }).applies).toBe(false)
  })
})

describe("statistics", () => {
  test("the resolver comes from the page's own settings", () => {
    const list = [
      { id: "default", name: "raw", servers: [] },
      { id: "custom", name: "raw", servers: [] },
      { id: "quad9", name: "Quad9", servers: ["192.0.2.9"] },
    ]
    expect(resolverInUse({ resolver: "quad9", custom: [] }, list)).toEqual({ name: "Quad9", address: "192.0.2.9" })
    expect(resolverInUse({ resolver: "default", custom: [] }, list)).toEqual({ name: "Server default", address: "" })
    expect(resolverInUse({ resolver: "custom", custom: ["192.0.2.1"] }, list)).toEqual({
      name: "Custom",
      address: "192.0.2.1",
    })
    expect(resolverInUse({ resolver: "gone", custom: [] }, list)).toEqual({ name: "gone", address: "" })
  })

  test("the rest of the domains has a name", () => {
    const rows = pagedDomains({
      averageMs: 0,
      blocked: 0,
      total: 1,
      trend: [],
      resolverName: "",
      resolverAddress: "",
      page: 1,
      pageSize: 1,
      domainsTotal: 1,
      domains: [{ domain: "(other)", queries: 1, blocked: 0 }],
    })
    expect(rows[0]?.domain).toBe("Other domains")
  })

  test("the server's page lands at its offset in a list as long as the total", () => {
    const rows = pagedDomains({
      averageMs: 1,
      blocked: 1,
      total: 2,
      trend: [],
      resolverName: "",
      resolverAddress: "",
      page: 2,
      pageSize: 2,
      domainsTotal: 5,
      domains: [
        { domain: "c.example", queries: 3, blocked: 0 },
        { domain: "d.example", queries: 2, blocked: 2 },
      ],
    })
    expect(rows).toHaveLength(5)
    expect(rows[2]).toEqual({ domain: "c.example", count: 3, blocked: false })
    expect(rows[3]).toEqual({ domain: "d.example", count: 2, blocked: true })
    expect(rows[0]).toEqual({ domain: "", count: 0 })
    expect(pagedDomains(undefined)).toEqual([])
  })

  test("the padded list is capped", () => {
    const rows = pagedDomains(
      {
        averageMs: 0,
        blocked: 0,
        total: 0,
        trend: [],
        resolverName: "",
        resolverAddress: "",
        page: 1,
        pageSize: 10,
        domainsTotal: 1_000_000,
        domains: [],
      },
      500,
    )
    expect(rows).toHaveLength(500)
  })
})

describe("block lists", () => {
  test("summary counts only lists in use", () => {
    expect(
      listsSummary([
        { id: "ads", enabled: true, domains: 10, updatedAt: "" },
        { id: "adult", enabled: false, domains: 99, updatedAt: "" },
        { id: "malware", enabled: true, domains: 5, updatedAt: "" },
      ]),
    ).toEqual({ lists: 2, domains: 15 })
  })

  test("a list in use without a download is pending until it arrives or fails", () => {
    const list = { id: "ads", enabled: true, domains: 0, updatedAt: "0001-01-01T00:00:00Z" }
    expect(listsPending([list])).toBe(true)
    expect(listsPending([{ ...list, enabled: false }])).toBe(false)
    expect(listsPending([{ ...list, error: "x" }])).toBe(false)
    expect(listsPending([{ ...list, updatedAt: "2026-12-05T04:00:00Z" }])).toBe(false)
    expect(listsPending([])).toBe(false)
  })

  test("descriptions", () => {
    const now = new Date(2026, 11, 5, 12, 0).getTime()
    const today = new Date(2026, 11, 5, 4, 0).toISOString()
    const earlier = new Date(2026, 11, 1, 4, 0).toISOString()
    expect(listDescription(undefined, now)).toBe("Not used")
    expect(listDescription({ id: "a", enabled: false, domains: 0, updatedAt: today }, now)).toBe("Not used")
    expect(listDescription({ id: "a", enabled: true, domains: 0, updatedAt: today, error: "x" }, now)).toBe(
      "Last update failed",
    )
    expect(listDescription({ id: "a", enabled: true, domains: 0, updatedAt: "0001-01-01T00:00:00Z" }, now)).toBe(
      "Not downloaded yet",
    )
    expect(listDescription({ id: "a", enabled: true, domains: 0, updatedAt: today }, now)).toMatch(/^Updated today /)
    expect(listDescription({ id: "a", enabled: true, domains: 0, updatedAt: earlier }, now)).toMatch(/^Updated Dec/)
  })
})

describe("custom servers", () => {
  test("accepts IP literals and https URLs only", () => {
    for (const ok of ["192.0.2.53", "2001:db8::1", "::1", "https://dns.example/dns-query", " 198.51.100.1 "]) {
      expect(validServer(ok)).toBe(true)
    }
    for (const bad of [
      "",
      "300.1.1.1",
      "dns.example",
      "http://dns.example",
      "https://user:pw@dns.example",
      "1::2::3",
      "a".repeat(300),
    ]) {
      expect(validServer(bad)).toBe(false)
    }
  })

  test("rows keep two inputs, saved lists drop blanks and stop at four", () => {
    expect(customRows([])).toEqual(["", ""])
    expect(customRows(["192.0.2.1", "192.0.2.2", "192.0.2.3"])).toHaveLength(3)
    expect(customServers([" 192.0.2.1 ", "", "192.0.2.2", "192.0.2.3", "192.0.2.4", "192.0.2.5"])).toEqual([
      "192.0.2.1",
      "192.0.2.2",
      "192.0.2.3",
      "192.0.2.4",
    ])
    expect(canSaveCustom(["", ""])).toBe(false)
    expect(canSaveCustom(["192.0.2.1", "nope"])).toBe(false)
    expect(canSaveCustom(["192.0.2.1", ""])).toBe(true)
  })
})

const row = (key: number, value: string) => ({ key, value, touched: true })

describe("custom server rows", () => {
  test("the panel's own save keeps the rows, with the empty ones", () => {
    const rows = [row(0, "192.0.2.1"), row(1, ""), row(2, "")]
    expect(syncRows(rows, ["192.0.2.1"])).toBe(rows)
  })

  test("a change from outside replaces them", () => {
    expect(syncRows([row(0, "192.0.2.1"), row(1, "")], ["192.0.2.7"]).map((r) => r.value)).toEqual(["192.0.2.7", ""])
  })

  test("clearing every server is a problem, untouched empty rows are not", () => {
    expect(customMissing([row(0, ""), row(1, " ")])).toBe(true)
    expect(customMissing([{ key: 0, value: "", touched: false }])).toBe(false)
    expect(customMissing([row(0, ""), row(1, "192.0.2.1")])).toBe(false)
  })
})

const text = (n: number) => Array.from({ length: n }, (_, i) => `d${i}.example`).join("\n")

describe("always allow", () => {
  test("a list over the limit is reported, not cut", () => {
    expect(parseAllowList(text(MAX_ALLOW)).over).toBe(0)
    expect(parseAllowList(text(MAX_ALLOW + 3)).over).toBe(3)
  })

  test("an edit keeps domains allowed while the dialog was open", () => {
    const opened = ["a.example", "b.example"]
    expect(editAllow([...opened, "new.example"], opened, ["b.example", "c.example"])).toEqual([
      "b.example",
      "new.example",
      "c.example",
    ])
    expect(editAllow([], ["a.example"], ["a.example"])).toEqual([])
  })

  test("domains are lowercased, deduplicated and checked", () => {
    expect(validDomain("*.Example.com")).toBe(true)
    expect(validDomain("a..example")).toBe(false)
    expect(validDomain("exa mple.com")).toBe(false)
    expect(validDomain("*.")).toBe(false)
    expect(validDomain("a".repeat(254))).toBe(false)
    expect(parseAllowList("Example.com\nexample.com, *.ads.example\n\n bad_domain ")).toEqual({
      domains: ["example.com", "*.ads.example"],
      invalid: ["bad_domain"],
      over: 0,
    })
    expect(addAllow(["example.com"], "EXAMPLE.com")).toEqual(["example.com"])
    expect(addAllow(["example.com"], "ads.example")).toEqual(["example.com", "ads.example"])
    expect(addAllow([], "not valid")).toEqual([])
  })

  test("hostile input stays linear and bounded", () => {
    const big = `${"a.".repeat(50_000)}!`
    const started = performance.now()
    expect(validDomain(big)).toBe(false)
    expect(parseAllowList(Array.from({ length: 2000 }, (_, i) => `d${i}.example`).join("\n")).over).toBe(1500)
    expect(performance.now() - started).toBeLessThan(1000)
  })
})

describe("log rows", () => {
  test("system lookups and names", () => {
    const names = { device: (id: string) => `dev ${id}`, app: (p: string) => `app ${p}` }
    const d = logDetail(
      { id: 1, blocked: true, device: "d1", exit: "", name: "ads.example", package: "", time: "2026-12-05T10:00:00Z" },
      names,
    )
    expect(d.app).toBe("System")
    expect(d.device).toBe("dev d1")
    expect(d.time).not.toBe("")
    expect(
      logDetail(
        { id: 2, blocked: false, device: "d1", exit: "", name: "x", package: "com.example", time: "bad" },
        names,
      ),
    ).toEqual({
      app: "app com.example",
      device: "dev d1",
      time: "",
    })
  })

  test("apps from several devices merge by package with a label", () => {
    expect(
      mergeApps([
        [
          { package: "com.example.b", label: "" },
          { package: "com.example.a", label: "Alpha" },
        ],
        [{ package: "com.example.b", label: "Beta" }],
      ]),
    ).toEqual([
      { pkg: "com.example.a", label: "Alpha" },
      { pkg: "com.example.b", label: "Beta" },
    ])
  })
})
