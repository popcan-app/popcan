import { expect, test } from "bun:test"
import type { BackupItem, BackupStatus } from "../../api/api.gen"
import { copiesState } from "./copies-model"

const st = (over: Partial<BackupStatus> = {}) => ({ phoneCopy: 50, ...over }) as BackupStatus
const item = (over: Partial<BackupItem>) => ({ id: "s", created: 50, status: "done", ...over }) as BackupItem
const state = (over: Partial<Parameters<typeof copiesState>[0]>) =>
  copiesState({ st: st(), items: [item({})], since: 100, ...over })

test("the page of the copies tells what goes on, then what went wrong", () => {
  expect(state({})).toBe("ok")
  expect(state({ work: "copy" })).toBe("copying")
  expect(state({ items: [item({ status: "running" })] })).toBe("copying")
  expect(state({ work: "restore" })).toBe("bringing")
  expect(state({ items: [item({ status: "failed", created: 60 }), item({})] })).toBe("failed")
  expect(state({ items: [item({ status: "failed", created: 60, error: "no-space" })] })).toBe("noRoom")
  expect(state({ items: [], st: st({ phoneCopy: undefined }) })).toBe("empty")
})

const weekly = (status: "skipped" | "failed" | "done", code?: string) => st({ weekly: { at: 60, status, code } })

test("the weekly copy says why it was not made, and that the phone was slow after it", () => {
  expect(state({ st: weekly("skipped", "busy") })).toBe("skipped")
  expect(state({ st: weekly("skipped", "no-space") })).toBe("noRoom")
  expect(state({ st: weekly("failed") })).toBe("failed")
  expect(state({ st: weekly("done", "slow-start"), items: [item({ trigger: "weekly" })] })).toBe("slow")
})

test("a copy that was brought back is told only to those who saw it happen", () => {
  const lastRestore = { id: "s", devicesSkipped: false, needsRestart: false, phoneOnly: true, finished: 120 }
  expect(state({ st: st({ lastRestore }) })).toBe("back")
  expect(state({ st: st({ lastRestore: { ...lastRestore, error: "failed" } }) })).toBe("restoreFailed")
  expect(state({ st: st({ lastRestore }), since: 130 })).toBe("ok")
})
