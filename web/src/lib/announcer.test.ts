import { expect, test } from "bun:test"
import { Announcer, type Spoken } from "./announcer"

test("the announcer passes messages on once within its gap", () => {
  let now = 0
  const a = new Announcer(() => now, 1000)
  const heard: Spoken[] = []
  const stop = a.subscribe((s) => heard.push(s))
  expect(a.say("  The phone   is asleep ")).toBe(true)
  expect(a.say("The phone is asleep")).toBe(false)
  expect(a.say("", "assertive")).toBe(false)
  now = 1500
  expect(a.say("The phone is asleep", "assertive")).toBe(true)
  stop()
  expect(a.say("Unheard")).toBe(true)
  expect(heard.map((s) => [s.id, s.text, s.politeness])).toEqual([
    [1, "The phone is asleep", "polite"],
    [2, "The phone is asleep", "assertive"],
  ])
})

test("the announcer stays bounded", () => {
  const a = new Announcer(() => 0, 1000)
  const heard: Spoken[] = []
  a.subscribe((s) => heard.push(s))
  a.say("x".repeat(10_000))
  for (let i = 0; i < 200; i++) a.say(`message ${i}`)
  expect(heard[0]?.text.length).toBe(500)
  expect(a.say("message 0")).toBe(true)
  expect(a.say("message 199")).toBe(false)
})
