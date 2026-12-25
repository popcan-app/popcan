import { expect, test } from "bun:test"
import type { BackupContent, BackupItem, OwnBackupStatus } from "../api/api.gen"
import { backupPlace, ownBackup } from "../testing/backups"
import {
  attemptsOf,
  contentId,
  contentName,
  contentReason,
  copySize,
  failureOf,
  followed,
  heroOf,
  keepsNothing,
  newestContents,
  nextDay,
  readBack,
  splitDone,
  weeklyMiss,
  wholeIn,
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
  devices: [],
  pinned: false,
  ...over,
})

const own = (over: Parameters<typeof ownBackup>[0] = {}) => ownBackup({ created: at, ...over })

const st = (over: Partial<OwnBackupStatus> = {}): OwnBackupStatus => ({
  bytes: 1,
  count: 1,
  places: 2,
  placesGood: 2,
  oneDisk: false,
  keySaved: true,
  ...over,
})

test("a copy that is not there says why", () => {
  expect(["interrupted", "no-space", undefined, "else"].map((error) => failureOf({ error }))).toEqual([
    "interrupted",
    "noSpace",
    "failed",
    "failed",
  ])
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
  const old = own({ id: "bk_old", created: at - 10, contents })
  const bad = own({ id: "bk_bad", created: at + 10, status: "failed", contents })
  expect(newestContents([old, bad])?.id).toBe("bk_old")
  expect(newestContents([old, own({ id: "bk_new" })])).toBeUndefined()
  expect(contentName(c)).toBe("shop · com.shop · files/a.db")
  expect(contentId(c)).not.toBe(contentId({ ...c, owner: "task:shop" }))
  expect(contentReason("phone-off")).toBe("phoneOff")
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

const hero = ({ st: over, ...more }: Partial<Omit<HeroInput, "st">> & { st?: Partial<OwnBackupStatus> } = {}) =>
  heroOf({
    st: st(over),
    items: [own()],
    places: [backupPlace(), backupPlace({ id: "nas", kind: "sftp" })],
    plan: { preset: "light" },
    phone: {},
    read: 0,
    ...more,
  })
const later = (over: Parameters<typeof ownBackup>[0]) => own({ id: "bk_2", created: at + 9, ...over })

test("the page speaks about the one thing that matters now", () => {
  expect(hero()).toBe("ok")
  expect(hero({ st: { restoring: { id: "bk_1", place: "here", step: "copy" } } })).toBe("restoring")
  expect(hero({ st: { pendingRestore: "bk_1" } })).toBe("ready")
  expect(hero({ st: { work: { kind: "backup" } } })).toBe("running")
  expect(hero({ st: { work: { kind: "check", place: "here" } } })).toBe("ok")
  expect(hero({ items: [later({ status: "running" }), own()] })).toBe("running")
  for (const blocked of ["key", "engine", "places"] as const)
    expect(hero({ st: { blocked, keySaved: false }, items: [later({ status: "failed" })] })).toBe("blocked")
  expect(hero({ items: [own(), later({ status: "failed", error: "no-space" })] })).toBe("failed")
  expect(hero({ items: [own({ status: "failed" }), later({})] })).toBe("ok")
  expect(hero({ items: [] })).toBe("empty")
  expect(hero({ st: { keySaved: false } })).toBe("unsaved")
  expect(hero({ placesBroken: true })).toBe("placesBroken")
  expect(hero({ placesBroken: true, st: { blocked: "places" } })).toBe("blocked")
  expect(hero({ plan: { preset: "off" } })).toBe("off")
  expect(hero({ items: [own({ unread: 3 })] })).toBe("unread")
  expect(hero({ st: { oneDisk: true } })).toBe("oneDisk")
  expect(hero({ phone: { weekly: { at: 9, status: "skipped", code: "no-space" } } })).toBe("noPhone")
})

const awayNas = (used: boolean) => backupPlace({ id: "nas", kind: "sftp", used, error: "away" })

test("a place counts only while new backups go there", () => {
  expect(hero({ places: [backupPlace(), awayNas(true)] })).toBe("place")
  expect(hero({ places: [backupPlace(), awayNas(false)] })).toBe("ok")
})

test("a restore that did not start is told until it is read", () => {
  const lastRestore = { id: "bk_1", needsRestart: false, error: "damaged" as const, finished: 10 }
  expect(hero({ st: { lastRestore } })).toBe("restoreFailed")
  expect(hero({ st: { lastRestore }, read: 10 })).toBe("ok")
})

test("a restore is told as done only after Popcan started anew with it ready", () => {
  const restored = { id: "bk_1", created: at, started: 5, ready: true }
  expect(hero({ restored, started: 6 })).toBe("restored")
  expect(hero({ restored, started: 5 })).toBe("ok")
  expect(hero({ restored: { ...restored, ready: false }, started: 6 })).toBe("ok")
})

test("a restore that was given up or never became ready is not told as done", () => {
  const r = { id: "bk_1", created: at, started: 5 }
  expect(followed(r, "bk_1", 5, true)?.ready).toBe(true)
  expect(followed(r, undefined, 6, true)).toBe(r)
  const ready = { ...r, ready: true }
  expect(followed(ready, undefined, 5, false)).toBe(ready)
  expect(followed(ready, undefined, 5, true)).toBeUndefined()
  expect(followed(ready, undefined, 6, true)).toBe(ready)
  expect(followed(ready, undefined, undefined, true)).toBe(ready)
})

test("only a place that has a backup whole can give it back", () => {
  const places = (["done", "waiting", "damaged", "kept"] as const).map((state) => ({ place: state, state }))
  expect(wholeIn({ places })).toEqual(["done"])
})

test("the newest thing read back counts, a trial that failed does not", () => {
  expect(readBack([backupPlace()])).toBeUndefined()
  const trial = { at: 9, backup: "bk_1" }
  expect(readBack([backupPlace({ checked: 5 }), backupPlace({ trial })])).toBe(9)
  expect(readBack([backupPlace({ checked: 5, trial: { ...trial, error: "damaged" } })])).toBe(5)
})

test("rules that keep nothing are seen", () => {
  const keep = { last: 0, daily: 0, weekly: 0, monthly: 0 }
  expect(keepsNothing({ keep })).toBe(true)
  expect(keepsNothing({ keep: { ...keep, monthly: 1 } })).toBe(false)
})
