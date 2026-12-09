import { describe, expect, test } from "bun:test"
import type { ExitView } from "../../api/api.gen"
import {
  ago,
  appChoices,
  applyErrorText,
  cardStatus,
  connectedCount,
  exitChoices,
  kindLabel,
  reconnectLabel,
  reconnectOptions,
  reconnectValue,
  routeLabels,
  statusText,
  trafficShare,
  trafficTotal,
  warningText,
} from "./exits-model"

function exit(over: Partial<ExitView> = {}): ExitView {
  return {
    addresses: [],
    dns: [],
    enabled: true,
    endpoint: "vpn.example.net:51820",
    id: "wg-home",
    kind: "wireguard",
    latencyMs: 0,
    name: "Home",
    routes: [],
    rx: 0,
    state: "up",
    status: "up",
    tx: 0,
    ...over,
  }
}

describe("exit choices", () => {
  test("direct first, VPNs, removed exits, block last", () => {
    const c = exitChoices([{ id: "wg-home", name: "Home" }], ["gone", "wg-home", "direct", "default", ""])
    expect(c.map((x) => [x.id, x.label, x.kind])).toEqual([
      ["direct", "Direct", "direct"],
      ["wg-home", "Home", "vpn"],
      ["gone", "Removed VPN", "missing"],
      ["block", "Block", "block"],
    ])
  })

  test("an exit can never shadow direct or block", () => {
    const c = exitChoices([
      { id: "block", name: "Fake" },
      { id: "a", name: "" },
    ])
    expect(c.map((x) => x.id)).toEqual(["direct", "a", "block"])
    expect(c[1]?.label).toBe("a")
  })

  test("the app picker starts with the default and names where it goes", () => {
    const c = appChoices([{ id: "wg", name: "Home" }], "default", "wg")
    expect(c[0]).toEqual({ id: "default", label: "Same as everything else (Home)", tone: "neutral", kind: "default" })
    expect(c.map((x) => x.id)).toEqual(["default", "direct", "wg", "block"])
    expect(appChoices([], "gone", "")[0]?.label).toBe("Same as everything else")
    expect(appChoices([], "gone", "").some((x) => x.id === "gone" && x.kind === "missing")).toBe(true)
  })
})

describe("VPN cards", () => {
  test("status follows the pool state and the switch", () => {
    expect(cardStatus(exit())).toBe("online")
    expect(cardStatus(exit({ state: "connecting" }))).toBe("connecting")
    expect(cardStatus(exit({ state: "down" }))).toBe("error")
    expect(cardStatus(exit({ state: "off" }))).toBe("offline")
    expect(cardStatus(exit({ enabled: false, state: "up" }))).toBe("offline")
  })

  test("status text shows latency, a probe and errors", () => {
    expect(statusText(exit())).toBe("Connected")
    expect(statusText(exit({ latencyMs: 12 }))).toBe("Connected · 12 ms")
    expect(statusText(exit({ latencyMs: 12 }), 30)).toBe("Connected · 30 ms")
    expect(statusText(exit({ state: "down" }))).toBe("No handshake · check the endpoint")
    expect(statusText(exit({ state: "down", error: "handshake" }))).toBe("Down · handshake")
    expect(statusText(exit({ enabled: false }))).toBe("Off")
    expect(statusText(exit({ state: "connecting" }))).toBe("Connecting")
  })

  test("handshake age", () => {
    const now = Date.parse("2026-12-05T12:00:00Z")
    expect(ago("2026-12-05T11:59:46Z", now)).toBe("14 s ago")
    expect(ago("2026-12-05T11:57:00Z", now)).toBe("3 min ago")
    expect(ago("2026-12-05T09:00:00Z", now)).toBe("3 h ago")
    expect(ago("2026-12-03T12:00:00Z", now)).toBe("2 d ago")
    expect(ago("2026-12-05T12:00:30Z", now)).toBe("0 s ago")
    expect(ago(undefined, now)).toBeUndefined()
    expect(ago("not a date", now)).toBeUndefined()
  })

  test("kinds and connected count", () => {
    expect(kindLabel("wireguard")).toBe("WireGuard")
    expect(kindLabel("other")).toBe("other")
    expect(connectedCount([exit(), exit({ state: "down" }), exit({ enabled: false })])).toBe(1)
  })

  test("routes name rules, apps and the default once each", () => {
    const names = {
      device: (id: string) => (id === "d1" ? "Phone" : id),
      app: (p: string) => (p === "com.example.bank" ? "Bankly" : p),
      rule: (id: string) => (id === "r2" ? 2 : undefined),
    }
    expect(
      routeLabels(
        [
          { kind: "default" },
          { kind: "rule", rule: "r2" },
          { kind: "rule", rule: "r9" },
          { kind: "app", package: "com.example.bank", device: "d1" },
          { kind: "app", package: "com.example.other" },
          { kind: "default" },
          { kind: "rule" },
        ],
        names,
      ),
    ).toEqual(["Everything else", "Rule 2", "r9", "Bankly on Phone", "com.example.other"])
  })
})

describe("traffic today", () => {
  test("names exits, keeps blocked connections and sorts by bytes", () => {
    const items = trafficShare(
      {
        items: [
          { exit: "block", bytes: 0, connections: 3 },
          { exit: "direct", bytes: 500, connections: 9 },
          { exit: "wg", bytes: 900, connections: 2 },
          { exit: "gone", bytes: 10, connections: 1 },
        ],
        total: 1410,
        measuredDirectOnlyForRouted: true,
      },
      [{ id: "wg", name: "Home" }],
    )
    expect(items.map((i) => [i.id, i.label, i.value, i.tone])).toEqual([
      ["wg", "Home", 900, "primary"],
      ["direct", "Direct", 500, "ok"],
      ["gone", "Removed VPN", 10, "agent"],
      ["block", "Blocked", 0, "danger"],
    ])
    expect(items[3]?.detail).toBe("3 connections blocked")
    expect(trafficShare(undefined, [])).toEqual([])
    expect(trafficTotal(undefined)).toBe("0 B")
    expect(trafficTotal({ items: [], total: 2048, measuredDirectOnlyForRouted: true })).toBe("2.0 KB")
  })
})

describe("safety and apply status", () => {
  test("reconnect labels round-trip, including a value outside the presets", () => {
    expect(reconnectLabel(0)).toBe("Never")
    expect(reconnectLabel(10)).toBe("10 s")
    expect(reconnectValue("30 s")).toBe(30)
    expect(reconnectValue("Never")).toBe(0)
    expect(reconnectValue("nope")).toBeUndefined()
    expect(reconnectOptions(10)).toEqual([5, 10, 30, 0])
    const odd = reconnectOptions(60)
    expect(odd).toEqual([5, 10, 30, 0, 60])
    expect(reconnectValue("60 s", odd)).toBe(60)
  })

  test("every documented warning and error code has its own text", () => {
    for (const w of ["no-dns-steering", "routed-lookups-direct", "udp-blocked-for-routed", "blocklist-unavailable"]) {
      expect(warningText(w)).not.toContain("internetp.")
      expect(warningText(w)).not.toContain(w)
    }
    expect(warningText("new-thing")).toBe("Network warning: new-thing")
    for (const c of ["sidecar", "egress", "guard", "compile", "blocklist", "unsupported"]) {
      expect(applyErrorText(c)).not.toContain("internetp.")
    }
    expect(applyErrorText("net.apps.set:busy")).toBe("The device refused a network change (net.apps.set:busy).")
    expect(applyErrorText("")).toBe("")
  })
})
