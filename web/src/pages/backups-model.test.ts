import { expect, test } from "bun:test"
import type { BackupContent, BackupItem, BackupStatus } from "../api/api.gen"
import {
  attemptsOf,
  checkedKey,
  contentId,
  contentName,
  contentReason,
  copySize,
  failureOf,
  followed,
  heroOf,
  newestContents,
  nextDay,
  splitDone,
  weeklyMiss,
  whyOf,
  type HeroInput,
} from "./backups-model"

const at = Date.UTC(2026, 11, 4, 12) / 1000

const b = (over: Partial<BackupItem>): BackupItem => ({
  id: "bk_1",
  trigger: "manual",
  status: "done",
  created: at,
  size: 1,
  parts: ["database"],
  contents: [],
  devices: [],
  pinned: false,
  keyHere: true,
  keyId: "k1",
  ...over,
})

const key = { id: "k1", created: 1, current: true, onServer: true, saved: true }
const st = (over: Partial<BackupStatus> = {}): BackupStatus => ({
  bytes: 1,
  count: 1,
  devicesReady: true,
  keep: 7,
  keyBroken: false,
  keys: [key],
  phoneBytes: 0,
  phoneCount: 0,
  phoneKeep: 7,
  running: false,
  schedule: "0 18 * * *",
  scheduleValid: true,
  ...over,
})

test("a backup that is not done says why", () => {
  expect(
    ["damaged", "newer", "key", "interrupted", "no-space", "too-large", undefined, "toString"].map((error) =>
      failureOf(b({ status: "failed", error })),
    ),
  ).toEqual(["damaged", "newer", "key", "interrupted", "noSpace", "tooLarge", "failed", "failed"])
})

test("a copy of the phone says what it was made for and its size when that is known", () => {
  expect(whyOf(b({ trigger: "weekly", phoneOnly: true }))).toBe("weekly")
  expect(whyOf(b({ phoneOnly: true }))).toBe("manual")
  expect(whyOf(b({ phoneOnly: true, label: "image" }))).toBe("image")
  expect(whyOf(b({ phoneOnly: true, label: "app:com.example.notes" }))).toEqual({ app: "com.example.notes" })
  expect(whyOf(b({}))).toBe("server")
  expect(copySize(b({ devices: [{ device: "phone", ref: "s1", size: 70 }] }))).toBe(70)
  expect(copySize(b({ devices: [{ device: "phone", ref: "s1" }] }))).toBeUndefined()
})

test("a failed attempt never hides a good one on the same day", () => {
  const days = attemptsOf([b({ status: "failed" }), b({ id: "bk_2" }), b({ id: "bk_3", status: "running" })])
  expect(days).toHaveLength(1)
  expect(days[0]?.status).toBe("ok")
})

test("the newest finished server backup says what skills asked for", () => {
  const c: BackupContent = { kind: "app", owner: "skill:shop", app: "com.shop", path: "files/a.db", files: 1, bytes: 5 }
  const contents = [c]
  const old = b({ id: "bk_old", created: at - 10, contents })
  const bad = b({ id: "bk_bad", created: at + 10, status: "failed", contents })
  expect(newestContents([old, bad])?.id).toBe("bk_old")
  expect(newestContents([old, b({ id: "bk_new" })])).toBeUndefined()
  expect(contentName(c)).toBe("shop · com.shop · files/a.db")
  expect(contentId(c)).not.toBe(contentId({ ...c, owner: "task:shop" }))
  expect(contentReason("phone-off")).toBe("phoneOff")
})

test("a checked key says what it opens", () => {
  const checked = { valid: true, keyId: "0123456789abcdef", current: false, backups: 0 }
  expect(checkedKey({ valid: false, current: false, backups: 0 })).toBe("incomplete")
  expect(checkedKey(checked)).toBe("none")
  expect(checkedKey({ ...checked, backups: 2 })).toBe("older")
  expect(checkedKey({ ...checked, current: true })).toBe("current")
})

test("a failed or damaged backup is never among those to bring back", () => {
  const all = [
    b({ id: "bk_old", created: at - 5 }),
    b({ id: "bk_ok" }),
    b({ id: "bk_failed", status: "failed" }),
    b({ id: "bk_damaged", status: "failed", error: "damaged" }),
    b({ id: "bk_now", status: "running" }),
  ]
  const { done, broken } = splitDone(all)
  expect(done.map((x) => x.id)).toEqual(["bk_ok", "bk_old"])
  expect(broken.map((x) => x.id)).toEqual(["bk_failed", "bk_damaged"])
})

const on = (day: number) => new Date(2026, 11, day, 18).getTime() / 1000

test("the next backup is today, tomorrow or on a day", () => {
  const now = new Date(2026, 11, 4, 14).getTime()
  expect([4, 5, 6].map((d) => nextDay(on(d), now))).toEqual(["today", "tomorrow", "other"])
})

test("a weekly copy that was missed counts until there is a newer one", () => {
  const weekly = { at: 100, status: "skipped" as const, code: "no-space" }
  expect(weeklyMiss({ weekly, phoneCopy: 50 })).toBe("noRoom")
  expect(weeklyMiss({ weekly, phoneCopy: 150 })).toBeUndefined()
  expect(weeklyMiss({ weekly: { ...weekly, code: "busy" } })).toBe("skipped")
  expect(weeklyMiss({ weekly: { at: 100, status: "done", code: "slow-start" }, phoneCopy: 50 })).toBeUndefined()
})

const hero = (over: Partial<HeroInput>) => heroOf({ st: st(), items: [b({})], read: 0, ...over })
const restore = { id: "bk_1", devicesSkipped: true, needsRestart: true }

test("the page speaks about the one thing that matters now", () => {
  expect(hero({})).toBe("ok")
  expect(hero({ st: st({ restoring: { id: "bk_1", step: "copy" } }) })).toBe("copyFirst")
  expect(hero({ st: st({ restoring: { id: "bk_1", step: "restore" } }) })).toBe("preparing")
  expect(hero({ st: st({ restoring: { id: "bk_1", step: "restore", phoneOnly: true } }) })).toBe("ok")
  expect(hero({ st: st({ pendingRestore: "bk_1" }) })).toBe("ready")
  expect(hero({ items: [b({ status: "running" })] })).toBe("running")
  expect(hero({ st: st({ keyBroken: true }) })).toBe("stopped")
  expect(hero({ items: [b({}), b({ created: at + 9, status: "failed", error: "no-space" })] })).toBe("failed")
  expect(hero({ items: [b({}), b({ created: at + 9, status: "failed", error: "damaged" })] })).toBe("ok")
  expect(hero({ items: [] })).toBe("empty")
  expect(hero({ st: st({ keys: [{ ...key, saved: false }] }) })).toBe("unsaved")
  expect(
    hero({
      st: st({
        keys: [
          { ...key, id: "k2" },
          { ...key, current: false },
        ],
      }),
    }),
  ).toBe("newKey")
  expect(hero({ st: st({ scheduleValid: false }) })).toBe("off")
  expect(hero({ st: st({ weekly: { at: 9, status: "skipped", code: "no-space" } }) })).toBe("noPhone")
})

test("a restore that did not start is told until it is read", () => {
  const lastRestore = { ...restore, error: "damaged" as const, finished: 10 }
  expect(hero({ st: st({ lastRestore }) })).toBe("restoreFailed")
  expect(hero({ st: st({ lastRestore }), read: 10 })).toBe("ok")
  expect(hero({ st: st({ lastRestore: { ...lastRestore, phoneOnly: true } }) })).toBe("ok")
})

test("a restore is told as done only after Popcan started anew with it ready", () => {
  const restored = { id: "bk_1", created: at, foreign: true, started: 5, ready: true }
  const items = [b({ keyHere: false, keyId: "other" })]
  expect(hero({ restored, started: 6 })).toBe("restored")
  expect(hero({ restored, started: 5 })).toBe("ok")
  expect(hero({ restored: { ...restored, ready: false }, started: 6 })).toBe("ok")
  expect(hero({ items })).toBe("foreign")
  expect(hero({ items, started: 6, restored: { ...restored, seen: true } })).toBe("once")
})

test("a restore that was given up or never became ready is not told as done", () => {
  const r = { id: "bk_1", created: at, foreign: false, started: 5 }
  expect(followed(r, "bk_1", 5, true)?.ready).toBe(true)
  expect(followed(r, undefined, 6, true)).toBe(r)
  const ready = { ...r, ready: true }
  expect(followed(ready, undefined, 5, false)).toBe(ready)
  expect(followed(ready, undefined, 5, true)).toBeUndefined()
  expect(followed(ready, undefined, 6, true)).toBe(ready)
  expect(followed(ready, undefined, undefined, true)).toBe(ready)
})
