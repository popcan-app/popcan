import { describe, expect, test } from "bun:test"
import type { ContactApps, ContactSyncStatus } from "../api/api.gen"
import {
  appRows,
  auditAction,
  contactForPeer,
  cardDevices,
  clientSettable,
  conflictRule,
  duplicatesOf,
  joinLabels,
  keepLabels,
  notReady,
  parseLabels,
  phoneLabelKey,
  readLevel,
  updateApp,
  visibilityInput,
} from "./contacts-model"

const syncStatus = (over: Partial<ContactSyncStatus> = {}): ContactSyncStatus => ({
  available: true,
  connected: true,
  supported: true,
  visibility: true,
  enabled: true,
  count: 0,
  syncedAt: 0,
  ...over,
})

const apps = (ready = true): ContactApps => ({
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

describe("phone sync", () => {
  test("card devices reflect supported phone and device source", () => {
    expect(cardDevices(syncStatus(), { source: "device" }, "Phone")).toEqual([
      { id: "phone", name: "Phone", kind: "phone", synced: true },
    ])
    expect(cardDevices(syncStatus(), { source: "local" }, "Phone")).toEqual([
      { id: "phone", name: "Phone", kind: "phone", synced: false },
    ])
    expect(cardDevices(syncStatus({ supported: false }), { source: "device" }, "Phone")).toEqual([])
  })
})

describe("app rows", () => {
  test("maps phone apps and checks ready state", () => {
    const ready = apps()
    const pending = apps(false)
    expect(appRows(ready)).toHaveLength(1)
    expect(appRows(undefined)).toEqual([])
    expect(notReady(ready)).toBe(false)
    expect(notReady(pending)).toBe(true)
  })
  test("an update keeps the app's label", () => {
    const next = updateApp(apps(), {
      package: "com.example.chat",
      label: "com.example.chat",
      mode: "some",
      contacts: ["ct_1"],
      groups: [],
      installed: true,
    })
    expect(next.apps[0]).toMatchObject({ mode: "some", label: "Chat", contacts: ["ct_1"] })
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
    expect(auditAction({ action: "visibility.some", target: "com.example.chat" })).toEqual({
      kind: "visibility",
      mode: "some",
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

test("a corrected number keeps its label, also when the lines move", () => {
  const old = [
    { value: "+15550101", label: "home" },
    { value: "+15550102", label: "work" },
  ]
  expect(keepLabels(["+15550101", "+15550199"], old).map((v) => v.label)).toEqual(["home", "work"])
  expect(keepLabels(["+15550102", "+15550101"], old).map((v) => v.label)).toEqual(["work", "home"])
  expect(keepLabels(["+15550199"], old).map((v) => v.label)).toEqual([undefined])
})
