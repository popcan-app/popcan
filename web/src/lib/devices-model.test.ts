import { expect, test } from "bun:test"
import type { DeviceLogEntry, Lease, Snapshot } from "../api/api.gen"
import {
  browserURL,
  cameraFileProblem,
  canGiveBack,
  displayText,
  driverOf,
  forwardsKeys,
  isLogLevel,
  logLines,
  logPackage,
  readPlace,
  storagePercent,
  streamFps,
  fpsChoices,
  VIEWER_FPS,
} from "./devices-model"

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

test("every screen has its own driver, and a taken one can go back", () => {
  const shop = lease({ display: 2 })
  expect(driverOf(snap([shop]), 2)).toEqual({ driver: "agent", agent: "Built-in agent" })
  expect(driverOf(snap([shop], true), 2).driver).toBe("agent")
  expect(driverOf(snap([lease({ display: 2, paused: true })]), 2)).toEqual({ driver: "you" })
  expect(canGiveBack(undefined)).toBe(false)
  expect(canGiveBack(snap([]))).toBe(false)
  expect(canGiveBack(snap([], true))).toBe(true)
  expect(canGiveBack(snap([], true), 2)).toBe(false)
  expect(canGiveBack(snap([lease({ display: 2, paused: true })]), 2)).toBe(true)
})

test("a place is two numbers on Earth", () => {
  expect(readPlace("52.5200, 13.4050")).toEqual({ latitude: 52.52, longitude: 13.405 })
  expect(readPlace("-33.8 151.2")).toEqual({ latitude: -33.8, longitude: 151.2 })
  for (const bad of ["", "52.5", "91, 0", "0, 181", "Berlin", "1,2,3"]) expect(readPlace(bad)).toBeUndefined()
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

function entry(over: Partial<DeviceLogEntry>): DeviceLogEntry {
  return {
    buffer: "main",
    level: "I",
    message: "opened",
    pid: 4211,
    tag: "notes",
    tid: 4230,
    time: 1765263600000,
    uid: 10071,
    ...over,
  }
}

test("log entries become output lines with their level", () => {
  const lines = logLines(
    [
      entry({}),
      entry({ level: "V" }),
      entry({ level: "W" }),
      entry({ level: "E" }),
      entry({ level: "F" }),
      entry({ level: "?" }),
    ],
    (ms) => String(ms),
  )
  expect(lines.map((l) => l.level)).toEqual(["info", "info", "warn", "error", "error", "info"])
  expect(lines[0]).toMatchObject({ time: "1765263600000", text: "I notes: opened" })
  expect(new Set(lines.map((l) => l.id)).size).toBe(lines.length)
  expect(logLines([], String)).toEqual([])
})

test("hostile log text loses controls and bidi overrides but keeps the rest", () => {
  const [line] = logLines(
    [entry({ tag: "\u202etag", message: "a\u0000b\u001b[31mc\u2066d\nnext\tcol <script>" })],
    String,
  )
  expect(line?.text).toBe("I tag: ab[31mcd\nnext\tcol <script>")
  expect(displayText("\u200f\u200eplain")).toBe("plain")
  expect(displayText("emoji 🙂 и текст")).toBe("emoji 🙂 и текст")
  expect(displayText("x".repeat(10_000))).toHaveLength(10_000)
})

test("log filters: levels and package names", () => {
  expect(isLogLevel("W")).toBe(true)
  expect(isLogLevel("X")).toBe(false)
  expect(isLogLevel("")).toBe(false)
  expect(logPackage("")).toBeUndefined()
  expect(logPackage("  com.example.notes ")).toBe("com.example.notes")
  expect(logPackage("com")).toBeNull()
  expect(logPackage("1com.example")).toBeNull()
  expect(logPackage("com..example")).toBeNull()
  expect(logPackage("com.example.")).toBeNull()
  expect(logPackage("com.exa mple")).toBeNull()
  expect(logPackage(`a.${"b".repeat(300)}`)).toBeNull()
})

test("only http and https URLs open in a browser window", () => {
  expect(browserURL(" https://example.com/a?b=1 ")).toBe("https://example.com/a?b=1")
  expect(browserURL("HTTP://example.com/")).toBe("HTTP://example.com/")
  for (const bad of [
    "",
    "javascript:alert(1)",
    "file:///sdcard",
    "about:blank",
    "ftp://example.com/",
    "https:example.com",
    "https://user:pw@example.com/",
    "https://example.com/a b",
    "https://example.com/\u202e",
    "https://example.com\\@evil.example/",
    `https://example.com/${"a".repeat(2100)}`,
  ]) {
    expect(browserURL(bad)).toBeNull()
  }
})

test("fpsChoices lists the options in order and keeps a value set elsewhere", () => {
  expect(fpsChoices(VIEWER_FPS, "30")).toEqual([15, 24, 30])
  expect(fpsChoices(VIEWER_FPS, "")).toEqual([15, 24, 30])
  expect(fpsChoices(VIEWER_FPS, "20")).toEqual([15, 20, 24, 30])
  expect(fpsChoices(VIEWER_FPS, "x")).toEqual([15, 24, 30])
  expect(fpsChoices(VIEWER_FPS, "-1")).toEqual([15, 24, 30])
})
