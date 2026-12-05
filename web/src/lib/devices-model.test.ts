import { expect, test } from "bun:test"
import type { Lease, Snapshot } from "../api/api.gen"
import { cameraFileProblem, driverOf, forwardsKeys, storagePercent, streamFps } from "./devices-model"

function lease(over: Partial<Lease>): Lease {
  return {
    AtomicMax: 0,
    acquired: "",
    display: 0,
    holder: { id: "h", kind: "agent", name: "Built-in agent" },
    id: "l",
    lost: false,
    paused: false,
    preempt: false,
    revoked: false,
    ...over,
  }
}

function snap(leases: Lease[], ownerPinned = false): Snapshot {
  return { displays: [], leases, maxDisplays: 8, ownerPinned, ownerPresent: true, queue: [] }
}

test("the driver is the agent holding display 0 unless the owner took over", () => {
  expect(driverOf(undefined)).toEqual({ driver: "you" })
  expect(driverOf(snap([lease({})]))).toEqual({ driver: "agent", agent: "Built-in agent" })
  expect(driverOf(snap([lease({})], true))).toEqual({ driver: "you" })
  expect(driverOf(snap([lease({ display: 2 })]))).toEqual({ driver: "you" })
  expect(driverOf(snap([lease({ revoked: true }), lease({ lost: true })]))).toEqual({ driver: "you" })
  expect(driverOf(snap([lease({ holder: { id: "o", kind: "owner", name: "You" } })]))).toEqual({ driver: "you" })
})

test("eco lowers the frame rate and only passthrough forwards keys", () => {
  expect(streamFps("eco")).toBeLessThan(streamFps("always-on"))
  expect(streamFps(undefined)).toBe(streamFps("on-demand"))
  expect(forwardsKeys("passthrough")).toBe(true)
  expect(forwardsKeys("device")).toBe(false)
  expect(forwardsKeys(undefined)).toBe(false)
})

test("storage percent needs a total and stays in range", () => {
  expect(storagePercent(5, 10)).toBe(50)
  expect(storagePercent(50, 10)).toBe(100)
  expect(storagePercent(5, undefined)).toBeUndefined()
  expect(storagePercent(5, 0)).toBeUndefined()
  expect(storagePercent(Number.NaN, 10)).toBeUndefined()
})

test("camera files must be small pictures", () => {
  expect(cameraFileProblem({ size: 10, type: "image/png" })).toBeUndefined()
  expect(cameraFileProblem({ size: 10, type: "image/svg+xml" })).toBe("type")
  expect(cameraFileProblem({ size: 9 << 20, type: "image/jpeg" })).toBe("size")
  expect(cameraFileProblem({ size: 0, type: "image/jpeg" })).toBe("size")
})
