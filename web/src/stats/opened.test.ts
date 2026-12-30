import { expect, test } from "bun:test"
import type { StatsOpened } from "../api/api.gen"
import { SECTIONS } from "../shell/sections"
import { openedOnce } from "./opened"

const settle = () => new Promise<void>((done) => setTimeout(done))

test("a section is told once for each UTC day and width", () => {
  const sent: StatsOpened[] = []
  let now = Date.UTC(2026, 11, 29, 23, 59)
  const tell = openedOnce(
    async (body) => void sent.push(body),
    () => now,
  )
  tell("home", true)
  tell("home", true)
  tell("home", false)
  tell("phone", true)
  expect(sent).toEqual([
    { section: "home", wide: true },
    { section: "home", wide: false },
    { section: "phone", wide: true },
  ])
  now += 60_000
  tell("home", true)
  expect(sent).toHaveLength(4)
})

test("what did not arrive is told at the next opening, and nobody hears of the failure", async () => {
  let tries = 0
  const tell = openedOnce(
    () => {
      tries++
      return Promise.reject(new Error("down"))
    },
    () => 0,
  )
  tell("home", true)
  await settle()
  tell("home", true)
  await settle()
  expect(tries).toBe(2)
})

test("every section of the panel but Help and Storage can be told", () => {
  const sent: string[] = []
  const tell = openedOnce(
    async (body) => void sent.push(body.section),
    () => 0,
  )
  for (const s of SECTIONS) if (s.id !== "help" && s.id !== "storage") tell(s.id, true)
  expect(sent).toHaveLength(SECTIONS.length - 2)
})
