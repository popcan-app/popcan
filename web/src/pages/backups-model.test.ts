import { describe, expect, test } from "bun:test"
import type { BackupContent, BackupItem } from "../api/api.gen"
import {
  PHONE,
  SERVER,
  attemptsOf,
  checkedKey,
  contentId,
  contentName,
  contentReason,
  failureOf,
  holds,
  kindOf,
  labelOf,
  newestContents,
  newestServer,
  restoringFor,
  rowsOf,
  sizeOf,
  splitDone,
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
  ...over,
})

const items = [
  b({ id: "bk_full", devices: [{ device: "phone", name: "Phone", ref: "s1", size: 0 }] }),
  b({
    id: "bk_one",
    trigger: "before-update",
    phoneOnly: true,
    label: "app:com.example.notes",
    devices: [{ device: "phone", name: "Phone", ref: "s2", size: 0 }],
  }),
  b({ id: "bk_bad", trigger: "before-update", status: "failed", phoneOnly: true, label: "image" }),
]

test("a backup that is not done says why when its file is at fault", () => {
  expect(
    ["damaged", "newer", "key", "interrupted", undefined].map((error) => failureOf(b({ status: "failed", error }))),
  ).toEqual(["damaged", "newer", "key", "failed", "failed"])
})

test("a phone's snapshot has its own size, and none when it is not known", () => {
  const full = b({ size: 9, devices: [{ device: "phone", ref: "s1", size: 70 }] })
  expect(sizeOf(full, SERVER)).toBe(9)
  expect(sizeOf(full, PHONE)).toBe(70)
  expect(sizeOf(b({ size: 0, phoneOnly: true, devices: [{ device: "phone", ref: "s1" }] }), PHONE)).toBeNaN()
})

test("the newest backup of the server is a finished one that holds the server", () => {
  const list = [
    b({ id: "bk_old", created: 1 }),
    b({ id: "bk_new", created: 2 }),
    b({ id: "bk_phone", created: 3, phoneOnly: true }),
    b({ id: "bk_bad", created: 4, status: "failed" }),
  ]
  expect(newestServer(list)?.id).toBe("bk_new")
  expect(newestServer([])).toBeUndefined()
})

describe("backups model", () => {
  test("rows are the server, then the phone when snapshots exist", () => {
    const rows = rowsOf(items, "This server")
    expect(rows.map((r) => [r.key, r.name, r.items.map((i) => i.id).join()])).toEqual([
      [SERVER, "This server", "bk_full"],
      [PHONE, "Phone", "bk_full,bk_one,bk_bad"],
    ])
    expect(rowsOf([], "s")).toHaveLength(1)
  })

  test("the phone row holds phone-only backups and server backups with its snapshot", () => {
    expect(holds(items[0]!, PHONE)).toBe(true)
    expect(holds(items[0]!, SERVER)).toBe(true)
    expect(holds(items[1]!, SERVER)).toBe(false)
    expect(holds(items[1]!, PHONE)).toBe(true)
    expect(holds(b({ id: "bk_srv" }), PHONE)).toBe(false)
  })

  test("labels and kinds", () => {
    expect(kindOf(items[1]!)).toBe("before-update")
    expect(kindOf(b({ trigger: "schedule" }))).toBe("scheduled")
    expect(labelOf(items[1]!, PHONE)).toEqual({ key: "app", app: "com.example.notes" })
    expect(labelOf(items[2]!, PHONE)).toEqual({ key: "image" })
    expect(labelOf(items[0]!, PHONE)).toEqual({ key: "full" })
    expect(labelOf(items[0]!, SERVER)).toEqual({ key: "server" })
    const weekly = b({ trigger: "weekly", phoneOnly: true })
    expect(kindOf(weekly)).toBe("scheduled")
    expect(labelOf(weekly, PHONE)).toEqual({ key: "weekly" })
  })

  test("a failed attempt never hides a good one on the same day", () => {
    const days = attemptsOf([b({ status: "failed" }), b({ id: "bk_2" }), b({ id: "bk_3", status: "running" })])
    expect(days).toHaveLength(1)
    expect(days[0]?.status).toBe("ok")
  })

  test("restore progress shows only on the row it belongs to", () => {
    expect(restoringFor({ id: "bk_full", step: "restore", progress: 46 }, SERVER)).toEqual({
      id: "bk_full",
      progress: 46,
    })
    expect(restoringFor({ id: "bk_full", step: "restore", progress: 46 }, PHONE)).toBeNull()
    expect(restoringFor({ id: "bk_full", step: "restore", phoneOnly: true }, PHONE)).toEqual({
      id: "bk_full",
      progress: null,
    })
    expect(restoringFor({ id: "bk_full", step: "restore", phoneOnly: true }, SERVER)).toBeNull()
    expect(restoringFor(undefined, SERVER)).toBeNull()
  })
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
  const key = { valid: true, keyId: "0123456789abcdef", current: false, backups: 0 }
  expect(checkedKey({ valid: false, current: false, backups: 0 })).toBe("incomplete")
  expect(checkedKey(key)).toBe("none")
  expect(checkedKey({ ...key, backups: 2 })).toBe("older")
  expect(checkedKey({ ...key, current: true })).toBe("current")
})

test("a failed or damaged backup is never among those to bring back", () => {
  const all = [
    b({ id: "bk_ok" }),
    b({ id: "bk_failed", status: "failed" }),
    b({ id: "bk_damaged", status: "failed", error: "damaged" }),
    b({ id: "bk_now", status: "running" }),
  ]
  const { done, broken } = splitDone(all)
  expect(done.map((x) => x.id)).toEqual(["bk_ok"])
  expect(broken.map((x) => x.id)).toEqual(["bk_failed", "bk_damaged"])
})
