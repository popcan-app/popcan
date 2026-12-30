import { expect, test } from "bun:test"
import { mainJob, mainState } from "../../testing/main-move"
import {
  addressAfter,
  canStopMain,
  mainPhases,
  mainProblem,
  mainWhy,
  notMovedLately,
  staysBefore,
  toDo,
} from "./main-model"

test("a move can be stopped as long as the server takes the order", () => {
  const can = mainJob().steps.filter((step) => canStopMain({ ...mainJob(), step: step as "warm" }))
  expect(can).toEqual(["check", "prepare", "warm"])
  expect(canStopMain(mainJob({ stopping: true }))).toBe(false)
  expect(canStopMain(mainJob({ code: "disk" }))).toBe(false)
})

test("every step of the server belongs to one phase", () => {
  expect(mainPhases("Attic").flatMap((p) => p.steps)).toEqual(mainJob().steps)
})

test("what hangs on the name is left to do only when the name changes", () => {
  const { changes } = mainState()
  expect(toDo(changes, false)).toEqual(["address", "passkeys", "calls", "backups"])
  expect(toDo(changes, true)).toEqual(["calls", "backups"])
  expect(toDo([{ thing: "agents", fate: "again" }], true)).toEqual(["agents"])
})

test("the address afterwards is said as far as it is known", () => {
  const here = "https://lab.example.net"
  expect(addressAfter({ panel: "", same: true }, here)).toEqual({ text: "Stays lab.example.net", same: true })
  expect(addressAfter({ panel: "https://lab.example.net", same: false }, here)).toEqual({
    text: "Stays lab.example.net, once you point it to the new server",
    same: true,
    point: "lab.example.net",
  })
  expect(addressAfter({ panel: "http://192.0.2.4:8080", same: false }, here)).toEqual({
    text: "192.0.2.4:8080",
    same: false,
  })
  expect(addressAfter({ panel: "", same: false }, here).same).toBe(false)
})

test("a name that only the owner can lead elsewhere stays the address", () => {
  const goes = [{ thing: "sign-ins" as const, fate: "goes" as const }]
  for (const panel of ["", "http://192.0.2.4:8080"]) {
    expect(addressAfter({ panel, same: false }, "https://lab.example.net", goes).point).toBe("lab.example.net")
    expect(addressAfter({ panel, same: false }, "http://192.0.2.1:8080", goes).same).toBe(false)
  }
  expect(addressAfter({ panel: "https://attic.example.com", same: false }, "https://lab.example.net", goes).same).toBe(
    false,
  )
})

test("Popcan can move on once the old copy is gone, although it could also go back", () => {
  const b = { keeps: true, back: true, heard: true, clearAt: 1 }
  expect(staysBefore(b)).toBe(true)
  expect(staysBefore({ ...b, keeps: false })).toBe(true)
  expect(staysBefore({ ...b, keeps: false, clearAt: 0 })).toBe(false)
  expect(staysBefore({ ...b, keeps: false, clearAt: 0, heard: false })).toBe(true)
  expect(staysBefore({ keeps: false, back: false, heard: false, clearAt: 1 })).toBe(false)
})

test("a problem is said about Popcan and never about the phone", () => {
  const codes = ["memory", "disk", "line", "root", "image", "binder", "processor", "engine", "move", "new-one"]
  for (const code of codes) expect(mainProblem({ code, hard: true })).not.toMatch(/phone|Android|machines\./)
  expect(mainProblem({ code: "copying", hard: true })).not.toBe(mainProblem({ code: "new-one", hard: true }))
  expect(mainProblem({ code: "memory", hard: true, need: 2 * 1024 ** 3, have: 1024 ** 3 })).toContain("2")
})

test("a move that did not end where it should is said for a day", () => {
  const job = mainJob({ status: "back", ended: 1_000 })
  expect(notMovedLately(job, 2_000_000)).toBe(true)
  expect(notMovedLately(job, (1_000 + 86_400) * 1000)).toBe(false)
  expect(notMovedLately(mainJob({ status: "done", ended: 1_000 }), 2_000_000)).toBe(false)
})

test("every reason for a move that ended is said in words of its own", () => {
  const other = mainWhy("something-new")
  const codes = [
    "address",
    "away",
    "busy",
    "copying",
    "data",
    "differs",
    "disk",
    "image",
    "interrupted",
    "late",
    "root",
    "shelf",
    "state",
    "stopped",
  ]
  for (const code of codes) expect(mainWhy(code)).not.toBe(other)
  expect(mainWhy("constructor")).toBe(other)
})
