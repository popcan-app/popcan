import { expect, test } from "bun:test"
import type { MachinePhoneMove } from "../../api/api.gen"
import { lasting, phonePhases, tooLong, undoneLately } from "./move-model"

const STEPS = [
  "check",
  "pull",
  "prepare",
  "warm",
  "stop",
  "last",
  "compare",
  "fit",
  "trial",
  "switch",
  "confirm",
  "start",
  "sweep",
]

test("a length of time is rounded to what people say", () => {
  const said = [0.2, 20, 89, 3000, 3599, 7200, 130_000, 200_000].map(lasting)
  expect(said).toEqual([
    "about 1 second",
    "about 20 seconds",
    "about 1 minute",
    "about 50 minutes",
    "about 1 hour",
    "about 2 hours",
    "about 36 hours",
    "about 2 days",
  ])
})

test("a move that Popcan would give up is known before", () => {
  expect(tooLong({ seconds: 86_400, pause: 1800 })).toBeUndefined()
  expect(tooLong({ seconds: 86_401, pause: 0 })).toBe("slow")
  expect(tooLong({ seconds: 0, pause: 1801 })).toBe("closed")
})

test("every step of a move of the phone stands in one phase", () => {
  expect(
    phonePhases("Attic")
      .flatMap((p) => p.steps)
      .toSorted(),
  ).toEqual(STEPS.toSorted())
})

test("only a move that failed within the last day is said", () => {
  const job = { status: "failed", ended: 1000 } as MachinePhoneMove
  expect(undoneLately(job, 1_000_000 + 86_399_000)).toBe(true)
  expect(undoneLately(job, 1_000_000 + 86_400_000)).toBe(false)
  expect(undoneLately({ ...job, status: "done" }, 1_000_000)).toBe(false)
})
