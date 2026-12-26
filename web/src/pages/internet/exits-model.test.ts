import { describe, expect, test } from "bun:test"
import type { ExitView } from "../../api/api.gen"
import { t } from "../../i18n"
import {
  ago,
  appChoices,
  appTrafficNote,
  applyErrorText,
  blockedText,
  cardStatus,
  connectedCount,
  downloadsText,
  exitChoices,
  exitPlace,
  firstVpn,
  fitName,
  kindLabel,
  MAX_CONFIG,
  nameTooLong,
  readConfig,
  reconnectLabel,
  reconnectOptions,
  reconnectValue,
  routeLabels,
  safetyInput,
  statusText,
  trafficShare,
  trafficTotal,
  warningText,
} from "./exits-model"

const name = (pkg: string) => (pkg === "com.example.tv" ? "TV" : pkg)

function exit(over: Partial<ExitView> = {}): ExitView {
  return {
    addresses: [],
    country: "",
    dns: [],
    enabled: true,
    endpoint: "vpn.example.net:51820",
    id: "wg-home",
    kind: "wireguard",
    latencyMs: 0,
    login: false,
    name: "Home",
    routes: [],
    rx: 0,
    state: "up",
    status: "up",
    tags: [],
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

  test("an app with its own choice never claims that choice is the default", () => {
    expect(appChoices([], "block", "block")[0]?.label).toBe("Same as everything else")
    expect(appChoices([{ id: "wg", name: "Home" }], "wg", "wg")[0]?.label).toBe("Same as everything else")
    expect(appChoices([], "default", "block")[0]?.label).toBe("Same as everything else (Block)")
  })

  test("a new rule starts with a live VPN, never a removed one", () => {
    expect(firstVpn([{ id: "wg", name: "Home" }])).toBe("wg")
    expect(firstVpn([])).toBe("direct")
  })
})

describe("VPN cards", () => {
  test("status follows the pool state and the switch", () => {
    expect(cardStatus(exit())).toBe("online")
    expect(cardStatus(exit({ state: "connecting" }))).toBe("connecting")
    expect(cardStatus(exit({ state: "down" }))).toBe("error")
    expect(cardStatus(exit({ enabled: false, state: "off" }))).toBe("offline")
    expect(cardStatus(exit({ enabled: false, state: "up" }))).toBe("offline")
  })

  test("an enabled exit is never shown as off", () => {
    expect(cardStatus(exit({ state: "off" }))).toBe("connecting")
    expect(cardStatus(exit({ state: "off", error: "setup" }))).toBe("error")
    expect(statusText(exit({ state: "off", error: "setup" }))).not.toBe("Off")
  })

  test("every error of the pool has its own text", () => {
    for (const error of ["handshake", "resolve", "bind", "setup", "probe"]) {
      const text = statusText(exit({ state: "down", error }))
      expect(text).not.toBe(`Down · ${error}`)
      expect(text).not.toContain("internetp.")
    }
    expect(statusText(exit({ state: "down", error: "constructor" }))).toBe("Down · constructor")
  })

  test("status text shows latency, a probe and errors", () => {
    expect(statusText(exit())).toBe("Connected")
    expect(statusText(exit({ latencyMs: 12 }))).toBe("Connected · 12 ms")
    expect(statusText(exit({ latencyMs: 12 }), true)).toBe("Measuring the latency")
    expect(statusText(exit({ state: "down" }))).toBe("No handshake · check the endpoint")
    expect(statusText(exit({ state: "down", error: "new-code" }))).toBe("Down · new-code")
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
    expect(kindLabel("openvpn")).toBe("OpenVPN profile")
    expect(kindLabel("other")).toBe("other")
    expect(connectedCount([exit(), exit({ state: "down" }), exit({ enabled: false })])).toBe(1)
  })

  test("routes name rules, apps and the default once each", () => {
    const names = {
      app: (p: string) => (p === "com.example.bank" ? "Bankly" : p),
      rule: (id: string) => (id === "r2" ? 2 : undefined),
    }
    expect(
      routeLabels(
        [
          { kind: "default" },
          { kind: "rule", rule: "r2" },
          { kind: "rule", rule: "r9" },
          { kind: "app", package: "com.example.bank" },
          { kind: "app", package: "com.example.other" },
          { kind: "default" },
          { kind: "rule" },
        ],
        names,
      ),
    ).toEqual(["Everything else", "Rule 2", "r9", "Bankly", "com.example.other"])
  })
})

describe("traffic today", () => {
  test("names exits, counts blocked connections apart and sorts by bytes", () => {
    const today = {
      items: [
        { exit: "block", bytes: 0, connections: 3 },
        { exit: "direct", bytes: 500, connections: 9 },
        { exit: "wg", bytes: 900, connections: 2 },
        { exit: "gone", bytes: 10, connections: 1 },
      ],
      total: 1410,
      measuredDirectOnlyForRouted: true,
    }
    const items = trafficShare(today, [{ id: "wg", name: "Home" }])
    expect(items.map((i) => [i.id, i.label, i.value, i.tone])).toEqual([
      ["wg", "Home", 900, "primary"],
      ["direct", "Direct", 500, "ok"],
      ["gone", "Removed VPN", 10, "agent"],
    ])
    expect(blockedText(today)).toBe("3 connections blocked")
    expect(blockedText({ ...today, items: [] })).toBeUndefined()
    expect(blockedText(undefined)).toBeUndefined()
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
    for (const w of [
      "no-dns-steering",
      "routed-lookups-direct",
      "udp-blocked-for-routed",
      "blocklist-unavailable",
      "exit-no-dns",
    ]) {
      expect(warningText(w)).not.toContain("internetp.")
      expect(warningText(w)).not.toContain(w)
    }
    expect(warningText("new-thing")).toBe("Network warning: new-thing")
    for (const c of ["sidecar", "egress", "guard", "compile", "blocklist", "unsupported"]) {
      expect(applyErrorText(c)).not.toContain("internetp.")
    }
    const listeners = ["listener:tcp", "listener:dns", "listener:dns-route", "listener:mitm"].map(applyErrorText)
    expect(new Set(listeners).size).toBe(4)
    for (const text of listeners) {
      expect(text).not.toContain("internetp.")
      expect(text).not.toContain("listener:")
    }
    expect(applyErrorText("net.apps.set:busy")).toContain(
      "(net.apps.set:busy), so the latest network settings are not in force",
    )
    expect(applyErrorText("net.apps.set:partial")).toContain("some apps")
    expect(applyErrorText("")).toBe("")
    expect(applyErrorText("net.state:apps")).toContain("does not follow")
  })

  test("downloads that do not go on say why and what helps", () => {
    const say = (
      state: "waiting" | "refused",
      why: "apps" | "missing" | "blocked" | "mixed" | "unknown",
      apps: string[],
    ) => downloadsText({ state, why, apps }, name)
    expect(downloadsText(undefined, name)).toBeUndefined()
    const waiting = say("waiting", "apps", ["com.example.tv", "com.example.notes"])
    expect(waiting?.title).toBe("Downloads are waiting")
    expect(waiting?.why).toContain("TV, com.example.notes")
    expect(waiting?.fix).toContain("com.android.providers.downloads")
    expect(say("refused", "blocked", ["com.example.tv"])?.why).toContain("TV")
    expect(say("refused", "blocked", [])?.why).toContain("everything")
    const all = [
      waiting,
      say("waiting", "missing", ["a"]),
      say("waiting", "unknown", []),
      say("refused", "blocked", ["a"]),
      say("refused", "blocked", []),
      say("refused", "mixed", ["a"]),
    ]
    expect(new Set(all.map((x) => x?.fix)).size).toBe(all.length)
  })
})

describe("an app's traffic note", () => {
  const steered = { exit: "wg", effective: "wg", steered: true }
  test("the device's apply error wins over the dry run", () => {
    expect(appTrafficNote(steered, { error: "sidecar" })).toEqual({ error: true, text: applyErrorText("sidecar") })
    expect(appTrafficNote({ ...steered, steered: false }, { error: "unsupported" })?.error).toBe(true)
  })

  test("without an error routed apps hear about UDP and others nothing", () => {
    expect(appTrafficNote(steered, { error: "" })).toMatchObject({ error: false })
    expect(appTrafficNote(steered, { error: "" })?.text).toContain("UDP")
    expect(appTrafficNote({ ...steered, steered: false }, { error: "" })).toBeUndefined()
    expect(appTrafficNote({ ...steered, waits: "m_attic" }, { error: "" })?.text).toBe(t("internetp.servers.later"))
    expect(appTrafficNote(undefined, undefined)).toBeUndefined()
  })
})

const file = (size: number, text: () => Promise<string>) => ({ size, text })

const message = (e: Error) => e.message

describe("importing", () => {
  test("names are measured in the server's bytes", () => {
    expect(nameTooLong("a".repeat(80))).toBe(false)
    expect(nameTooLong("д".repeat(40))).toBe(false)
    expect(nameTooLong("д".repeat(41))).toBe(true)
    expect(nameTooLong(` ${"a".repeat(80)} `)).toBe(false)
    expect(fitName("д".repeat(41))).toBe("д".repeat(40))
    expect(fitName("🥫".repeat(30))).toBe("🥫".repeat(20))
    expect(fitName("home")).toBe("home")
  })

  test("a config file that is too big or unreadable says so", async () => {
    expect(await readConfig(file(3, () => Promise.resolve("abc")))).toBe("abc")
    expect(await readConfig(file(MAX_CONFIG + 1, () => Promise.resolve("x"))).catch(message)).toContain("16 KB")
    expect(await readConfig(file(3, () => Promise.reject(new Error("NotReadableError")))).catch(message)).toBe(
      "The file can't be read",
    )
  })
})

describe("safetyInput", () => {
  test("always carries the LAN choice, so a save never resets it", () => {
    expect(safetyInput({ killSwitch: true, vpnDns: true, reconnect: 10, version: 3 })).toEqual({
      killSwitch: true,
      vpnDns: true,
      reconnect: 10,
      version: 3,
      lan: "auto",
      lanSubnets: [],
    })
    const custom = {
      killSwitch: false,
      vpnDns: true,
      reconnect: 30,
      version: 4,
      lan: "custom",
      lanSubnets: ["10.0.0.0/8"],
    }
    expect(safetyInput({ ...custom, lan: "custom" })).toEqual({ ...custom, lan: "custom" })
  })
})

test("the country and the tags of an exit are cleaned and checked", () => {
  expect(exitPlace(" de ", "Shop, bank shop")).toEqual({
    country: "DE",
    countryOk: true,
    tags: ["bank", "shop"],
    tagsOk: true,
  })
  expect(exitPlace("", "")).toEqual({ country: "", countryOk: true, tags: [], tagsOk: true })
  expect(exitPlace("d1", "a_b")).toMatchObject({ countryOk: false, tagsOk: false })
  expect(exitPlace("", "a b c d e f g h i").tagsOk).toBe(false)
})
