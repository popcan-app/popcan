import { describe, expect, test } from "bun:test"
import { jobKey, resultKey, runError, startTimes, statusTone } from "./upkeep-model"

describe("service time", () => {
  test("start times are every half hour in the server's form", () => {
    const all = startTimes()
    expect(all).toHaveLength(48)
    expect(all[0]).toBe("00:00")
    expect(all[7]).toBe("03:30")
    expect(all.at(-1)).toBe("23:30")
    expect(all.every((v) => /^\d{2}:\d{2}$/.test(v))).toBe(true)
  })

  test("a start set off the half hour is still offered", () => {
    const all = startTimes("03:15")
    expect(all).toHaveLength(49)
    expect(all.slice(6, 9)).toEqual(["03:00", "03:15", "03:30"])
    expect(startTimes("03:30")).toHaveLength(48)
    expect(startTimes("nonsense")).toHaveLength(48)
  })

  test("a refused run says why", () => {
    expect(runError(409)).toBe("settings.upkeep.run.busy")
    expect(runError(500)).toBe("settings.upkeep.run.failed")
    expect(runError(undefined)).toBe("settings.upkeep.run.failed")
  })

  test("a code wins over the status", () => {
    expect(resultKey({ job: "phoneImage", status: "failed", code: "rolled-back" })?.key).toBe(
      "settings.upkeep.result.rolledBack",
    )
    expect(resultKey({ job: "dexopt", status: "skipped", code: "unsupported" })?.key).toBe(
      "settings.upkeep.result.unsupported",
    )
    expect(resultKey({ job: "apps", status: "failed", code: "nosuch" })?.key).toBe("settings.upkeep.result.error")
    expect(resultKey({ job: "phoneImage", status: "skipped", code: "busy" })?.key).toBe("settings.upkeep.result.busy")
  })

  test("the weekly copy of the phone has its own words", () => {
    expect(jobKey("phoneCopy")).toBe("settings.upkeep.job.phoneCopy")
    const cases = [
      { status: "done", code: undefined, want: "settings.upkeep.result.phoneCopy" },
      { status: "done", code: "slow-start", want: "settings.upkeep.result.slowStart" },
      { status: "skipped", code: "no-space", want: "settings.upkeep.result.noSpace" },
    ] as const
    for (const c of cases) expect(resultKey({ job: "phoneCopy", ...c })?.key).toBe(c.want)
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
