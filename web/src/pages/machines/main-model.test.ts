import { expect, test } from "bun:test"
import { mainJob, mainState } from "../../testing/main-move"
import { addressAfter, canStopMain, mainPhases, mainProblem, mainWhy, notMovedLately, toDo } from "./main-model"

test("a move can be stopped until the other server has the role", () => {
  const can = mainJob().steps.filter((step) => canStopMain({ ...mainJob(), step: step as "warm" }))
  expect(can).toEqual(["check", "prepare", "warm", "freeze", "last"])
  expect(canStopMain(mainJob({ stopping: true }))).toBe(false)
})

test("every step of the server belongs to one phase", () => {
  expect(mainPhases("Attic").flatMap((p) => p.steps)).toEqual(mainJob().steps)
})

test("what hangs on the name is left to do only when the name changes", () => {
  const { changes } = mainState()
  expect(toDo(changes, false)).toEqual(["address", "passkeys", "calls", "backups"])
  expect(toDo(changes, true)).toEqual(["calls", "backups"])
})

test("the address afterwards is said as far as it is known", () => {
  const here = "https://lab.example.net"
  expect(addressAfter({ panel: "", same: true }, here)).toEqual({ text: "Stays lab.example.net", same: true })
  expect(addressAfter({ panel: "https://lab.example.net", same: false }, here)).toEqual({
    text: "Stays lab.example.net, once you point it to the new server",
    same: true,
  })
  expect(addressAfter({ panel: "http://192.0.2.4:8080", same: false }, here)).toEqual({
    text: "192.0.2.4:8080",
    same: false,
  })
  expect(addressAfter({ panel: "", same: false }, here).same).toBe(false)
})

test("a problem is said about Popcan and never about the phone", () => {
  const codes = ["memory", "disk", "line", "root", "image", "binder", "processor", "engine", "move", "new-one"]
  for (const code of codes) expect(mainProblem({ code, hard: true })).not.toMatch(/phone|Android|machines\./)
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
  const codes = ["address", "away", "busy", "differs", "disk", "image", "interrupted", "late", "root", "stopped"]
  for (const code of codes) expect(mainWhy(code)).not.toBe(other)
  expect(mainWhy("constructor")).toBe(other)
})
