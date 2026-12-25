import { expect, test } from "bun:test"
import type { AppRow, DeviceDisplay, Snapshot } from "../api/api.gen"
import { chosenScreen, phoneScreens } from "./phone-screens"

const row = (pkg: string, more: Partial<AppRow> = {}): AppRow => ({
  app: pkg,
  package: pkg,
  label: pkg,
  user: 0,
  asks: [],
  enabled: true,
  state: "ready",
  system: false,
  unread: 0,
  versionCode: 1,
  ...more,
})
const display = (id: number, name?: string): DeviceDisplay => ({
  id,
  name,
  dpi: 1,
  height: 1,
  width: 1,
  popcan: id > 0,
})
const lease = (id: number, more = {}): Snapshot["leases"][number] => ({
  AtomicMax: 0,
  acquired: "",
  display: id,
  holder: { id: `w${id}`, kind: "agent", name: "Night check" },
  id: `l${id}`,
  lost: false,
  paused: false,
  preempt: false,
  revoked: false,
  ...more,
})
const slots = (...leases: Snapshot["leases"]): Snapshot => ({
  displays: [],
  leases,
  maxDisplays: 4,
  ownerPinned: false,
  ownerPresent: false,
  queue: [],
})
const brief = (...a: Parameters<typeof phoneScreens>) =>
  phoneScreens(...a).map((s) => [s.display, s.item.title, s.item.app, s.item.state, s.href])

test("the owner's own screen is there before anything is known", () => {
  expect(brief([], [], undefined, true)).toEqual([[0, "Your screen", "The phone", "own", undefined]])
})

test("every task has its screen, with its state and the way to it", () => {
  const ask = { at: 1, id: "a", item: "inb_1", kind: "ask" as const, title: "Pay?" }
  const apps = [
    row("com.example.notes", { use: { display: 0, kind: "owner" } }),
    row("com.example.post", { use: { display: 3, kind: "agent", chat: "c1", title: "Find my parcels" } }),
    row("com.example.shop", { use: { display: 2, kind: "agent", chat: "c2", title: "Order" }, asks: [ask] }),
    row("com.example.bank", { use: { display: 4, kind: "skill", task: "t1", title: "Statement", paused: true } }),
    row("com.example.news", { use: { display: 5, kind: "client", title: "Read" } }),
    row("com.example.idle"),
  ]
  expect(brief(apps, [display(0), display(2)], undefined, true)).toEqual([
    [0, "Your screen", "com.example.notes", "own", undefined],
    [2, "Order", "com.example.shop", "needs-you", "/agent/c2"],
    [3, "Find my parcels", "com.example.post", "working", "/agent/c1"],
    [4, "Statement", "com.example.bank", "paused", "/tasks/t1"],
    [5, "Read", "com.example.news", "working", "/apps/com.example.news"],
  ])
})

test("an agent on the main screen is told there, and stays the owner's screen by name", () => {
  const apps = [row("com.example.post", { use: { display: 0, kind: "agent", chat: "c1", title: "Parcels" } })]
  expect(brief(apps, [display(0)], undefined, true)).toEqual([
    [0, "Your screen", "com.example.post", "working", "/agent/c1"],
  ])
})

test("a screen without a known app is listed, by its work or its own name", () => {
  expect(
    brief([], [display(0), display(6, "Browser"), display(7)], slots(lease(8), lease(9, { revoked: true })), true),
  ).toEqual([
    [0, "Your screen", "The phone", "own", undefined],
    [6, "Browser", "The phone", "own", undefined],
    [7, "Screen 7", "The phone", "own", undefined],
    [8, "Night check", "The phone", "working", undefined],
  ])
})

test("of two apps on one screen the one that waits for the owner counts, and icons are asked for only while the phone answers", () => {
  const ask = { at: 1, id: "a", kind: "sign-in" as const }
  const use = { display: 2, kind: "agent" as const, chat: "c", title: "Both" }
  const apps = [row("com.example.a", { use }), row("com.example.b", { use, asks: [ask] })]
  const [, both] = phoneScreens(apps, [], undefined, false)
  expect([both?.item.app, both?.item.state, both?.item.iconSrc]).toEqual(["com.example.b", "needs-you", undefined])
  expect(phoneScreens(apps, [], undefined, true)[1]?.item.iconSrc).toContain("com.example.b/icon")
})

test("the asked screen counts until the phone says it is not there", () => {
  const screens = phoneScreens([], [display(0), display(2)], undefined, true)
  expect(chosenScreen(screens, undefined, true)).toEqual({ display: 0, gone: false })
  expect(chosenScreen(screens, 2, true)).toEqual({ display: 2, gone: false })
  expect(chosenScreen(screens, 7, false)).toEqual({ display: 7, gone: false })
  expect(chosenScreen(screens, 7, true)).toEqual({ display: 0, gone: true })
})
