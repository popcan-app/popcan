import { describe, expect, test } from "bun:test"
import { jobKey, resultKey, startTimes, statusTone } from "./upkeep-model"

describe("service time", () => {
  test("start times are every half hour in the server's form", () => {
    const all = startTimes()
    expect(all).toHaveLength(48)
    expect(all[0]).toBe("00:00")
    expect(all[7]).toBe("03:30")
    expect(all.at(-1)).toBe("23:30")
    expect(all.every((v) => /^\d{2}:\d{2}$/.test(v))).toBe(true)
  })

  test("a code wins over the status", () => {
    expect(resultKey({ job: "phoneImage", status: "failed", code: "rolled-back" })?.key).toBe(
      "settings.upkeep.result.rolledBack",
    )
    expect(resultKey({ job: "dexopt", status: "skipped", code: "unsupported" })?.key).toBe(
      "settings.upkeep.result.unsupported",
    )
    expect(resultKey({ job: "apps", status: "failed", code: "nosuch" })?.key).toBe("settings.upkeep.result.error")
  })

  test("only the clean-up counts bytes", () => {
    expect(resultKey({ job: "cleanup", status: "done", count: 10 })).toEqual({
      key: "settings.upkeep.result.cleanup",
      bytes: true,
    })
    expect(resultKey({ job: "apps", status: "done", count: 2 })?.bytes).toBe(false)
    expect(resultKey({ job: "unknown", status: "done" })).toBeUndefined()
    expect(resultKey({ job: "apps", status: "late" })?.key).toBe("settings.upkeep.result.late")
  })

  test("unknown jobs and statuses stay plain", () => {
    expect(jobKey("toString")).toBeUndefined()
    expect(jobKey("apps")).toBe("settings.upkeep.job.apps")
    expect(statusTone("failed")).toBe("danger")
    expect(statusTone("weird")).toBe("neutral")
  })
})
