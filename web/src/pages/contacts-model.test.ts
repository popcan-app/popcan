import { describe, expect, test } from "bun:test"
import type { ContactDeviceApps, ContactSyncDevice } from "../api/api.gen"
import {
  appRows,
  auditAction,
  contactForPeer,
  cardDevices,
  clientSettable,
  conflictRule,
  deviceName,
  duplicatesOf,
  joinLabels,
  notReady,
  parseLabels,
  phoneLabelKey,
  primaryPeer,
  readLevel,
  rowId,
  splitRowId,
  syncedDevices,
  updateApp,
  visibilityDevices,
  visibilityInput,
} from "./contacts-model"

const dev = (id: string, over: Partial<ContactSyncDevice> = {}): ContactSyncDevice => ({
  id,
  name: `Device ${id}`,
  kind: "phone",
  connected: true,
  supported: true,
  visibility: true,
  enabled: true,
  count: 0,
  syncedAt: 0,
  ...over,
})

const apps = (device: string, ready = true): ContactDeviceApps => ({
  device,
  supported: true,
  ready,
  apps: [{ package: "com.example.chat", label: "Chat", mode: "all", contacts: [], groups: [], installed: true }],
})

describe("settings values", () => {
  test("unknown levels and rules fall back safely", () => {
    expect(readLevel("all")).toBe("all")
    expect(readLevel("everything")).toBe("none")
    expect(readLevel("")).toBe("none")
    expect(conflictRule("device")).toBe("device")
    expect(conflictRule("ask")).toBe("newest")
  })
  test("labels are trimmed, folded, deduplicated and capped", () => {
    expect(parseLabels(" Family ,  close   friends,,Family")).toEqual(["Family", "close friends"])
    expect(parseLabels("x".repeat(100))[0]).toHaveLength(60)
    expect(parseLabels(Array.from({ length: 80 }, (_, i) => `l${i}`).join(","))).toHaveLength(50)
    expect(joinLabels(["a", " b ", "a"])).toBe("a, b")
    expect(parseLabels("")).toEqual([])
  })
})

describe("duplicates", () => {
  test("both sides of a pair point at each other, first pair wins", () => {
    const m = duplicatesOf([
      { id: "a", other: "b", reason: "phone" },
      { id: "a", other: "c", reason: "name" },
    ])
    expect(m.get("a")).toBe("b")
    expect(m.get("b")).toBe("a")
    expect(m.get("c")).toBe("a")
    expect(duplicatesOf([]).size).toBe(0)
  })
})

describe("devices", () => {
  const list = [dev("d1"), dev("d2", { supported: false }), dev("d3", { kind: "tablet", name: "" })]
  test("card devices are the supported ones, synced when the contact is there", () => {
    expect(cardDevices(list, { devices: ["d3"] })).toEqual([
      { id: "d1", name: "Device d1", kind: "phone", synced: false },
      { id: "d3", name: "d3", kind: "tablet", synced: true },
    ])
    expect(cardDevices([], { devices: [] })).toEqual([])
  })
  test("names fall back to ids", () => {
    expect(deviceName(list, "d3")).toBe("d3")
    expect(deviceName(list, "zz")).toBe("zz")
  })
  test("visibility needs the feature and a running device", () => {
    expect(
      visibilityDevices([dev("a"), dev("b", { connected: false }), dev("c", { visibility: false })]).map((d) => d.id),
    ).toEqual(["a"])
  })
  test("synced count skips devices with sync off or no support", () => {
    expect(syncedDevices([dev("a"), dev("b", { enabled: false }), dev("c", { supported: false })])).toBe(1)
  })
})

describe("app rows", () => {
  test("row ids round-trip and refuse junk", () => {
    expect(splitRowId(rowId("d1", "com.example.chat"))).toEqual({ device: "d1", pkg: "com.example.chat" })
    expect(splitRowId("nosep")).toBeUndefined()
    expect(splitRowId("\u0000x")).toBeUndefined()
    expect(splitRowId("x\u0000")).toBeUndefined()
  })
  test("filter by device", () => {
    const all = [apps("d1"), apps("d2", false)]
    const devices = [dev("d1"), dev("d2")]
    expect(appRows(devices, all, "all")).toHaveLength(2)
    expect(appRows(devices, all, "d2").map((r) => r.deviceName)).toEqual(["Device d2"])
    expect(appRows(devices, [], "all")).toEqual([])
    expect(notReady(all, "d1")).toBe(false)
    expect(notReady(all, "all")).toBe(true)
  })
  test("an update keeps the app's label", () => {
    const next = updateApp([apps("d1"), apps("d2")], "d2", {
      package: "com.example.chat",
      label: "com.example.chat",
      mode: "some",
      contacts: ["ct_1"],
      groups: [],
      installed: true,
    })
    expect(next[0]?.apps[0]?.mode).toBe("all")
    expect(next[1]?.apps[0]).toMatchObject({ mode: "some", label: "Chat", contacts: ["ct_1"] })
  })
  test("visibility input sends lists only for some", () => {
    expect(visibilityInput("none", ["x"], ["y"])).toEqual({ mode: "none" })
    expect(visibilityInput("some", ["a", "a"], ["c", "c", "d"])).toEqual({
      mode: "some",
      groups: ["a"],
      contacts: ["c", "d"],
    })
    expect(
      visibilityInput(
        "some",
        [],
        Array.from({ length: 10005 }, (_, i) => `ct_${i}`),
      ).contacts,
    ).toHaveLength(10000)
  })
})

describe("audit", () => {
  test("actions parse, junk becomes other", () => {
    expect(auditAction({ action: "read.get", target: "ct_1" })).toEqual({ kind: "read", what: "get" })
    expect(auditAction({ action: "visibility.some", target: "d1 com.example.chat" })).toEqual({
      kind: "visibility",
      mode: "some",
      device: "d1",
      pkg: "com.example.chat",
    })
    expect(auditAction({ action: "merge", target: "ct_1 ct_2" })).toEqual({ kind: "merge", keep: "ct_1", drop: "ct_2" })
    expect(auditAction({ action: "read.everything", target: "" })).toEqual({ kind: "other" })
    expect(auditAction({ action: "visibility.few", target: "" })).toEqual({ kind: "other" })
    expect(auditAction({ action: "", target: "" })).toEqual({ kind: "other" })
  })
})

describe("calls", () => {
  const people = [
    { id: "a", phones: [{ value: "+1 (555) 010-1" }] },
    { id: "b", phones: [{ value: "" }, { value: "+1 555 0100" }] },
  ]
  test("a call finds the contact by any of its phones", () => {
    expect(contactForPeer(people, "+15550100")).toBe("b")
    expect(contactForPeer(people, "+15550101")).toBe("a")
    expect(contactForPeer(people, "+15550199")).toBeUndefined()
    expect(contactForPeer(people, "anonymous")).toBeUndefined()
    expect(contactForPeer([], "")).toBeUndefined()
  })
  test("the primary peer is the first phone with digits", () => {
    expect(primaryPeer([{ value: "" }, { value: "+1 555 0100" }])).toBe("+15550100")
    expect(primaryPeer([{ value: "ext" }])).toBeUndefined()
    expect(primaryPeer([])).toBeUndefined()
  })
})

describe("phoneLabelKey", () => {
  test("known labels, device types and custom labels", () => {
    expect(phoneLabelKey("mobile")).toBe("contacts.label.mobile")
    expect(phoneLabelKey("work_mobile")).toBe("contacts.label.workMobile")
    expect(phoneLabelKey("assistant")).toBe("contacts.label.assistant")
    expect(phoneLabelKey("Boat")).toBeUndefined()
    expect(phoneLabelKey("toString")).toBeUndefined()
    expect(phoneLabelKey("")).toBeUndefined()
  })
})

describe("clientSettable", () => {
  test("only tokens read contacts today", () => {
    expect(clientSettable("token")).toBe(true)
    expect(clientSettable("agent")).toBe(false)
    expect(clientSettable("task")).toBe(false)
    expect(clientSettable("stranger")).toBe(false)
  })
})
