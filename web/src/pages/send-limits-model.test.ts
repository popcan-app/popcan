import { expect, test } from "bun:test"
import type { AskLimit } from "../api/api.gen"
import {
  CHANNELS,
  limitKey,
  limitPath,
  limitsDraft,
  limitsOf,
  parseSendLimit,
  PERIODS,
  stoppedText,
  usedText,
} from "./send-limits-model"

test("an empty field is no limit and 0 is one", () => {
  expect(parseSendLimit("")).toBe("")
  expect(parseSendLimit("  ")).toBe("")
  expect(parseSendLimit("0")).toBe("0")
  expect(parseSendLimit(" 007 ")).toBe("7")
  expect(parseSendLimit("100000")).toBe("100000")
  for (const bad of ["100001", "-1", "1.5", "1e3", "five", "٥", "9999999"]) expect(parseSendLimit(bad)).toBeUndefined()
})

test("how much is used", () => {
  expect(usedText({ used: 3, limit: 5 }, "day")).toBe("3 of 5 today")
  expect(usedText({ used: 3, limit: 0 }, "week")).toBe("Always asks")
  expect(usedText({ used: 0, limit: 0 }, "day")).toBe("Always asks")
  expect(usedText({ used: 3 }, "month")).toBe("3 in 30 days")
  expect(usedText(undefined, "day")).toBeUndefined()
})

test("a request says which limit stopped it and where to change it", () => {
  const sms: AskLimit = { channel: "sms", period: "day", used: 5, limit: 5, count: 1 }
  expect(stoppedText(sms)).toBe("Your SMS limit stopped this message: 5 of 5 today.")
  expect(limitPath(sms)).toBe("/agent?tab=settings")
  const mail: AskLimit = {
    channel: "mail",
    period: "month",
    used: 190,
    limit: 200,
    count: 50,
    task: "task_1",
    taskName: "Digest",
  }
  expect(stoppedText(mail)).toBe(
    "The mail limit of the task Digest stopped this message: 190 of 200 in 30 days. This mail has 50 recipients.",
  )
  expect(limitPath(mail)).toBe("/tasks/task_1")
})

test("a limit of 0 is said in words", () => {
  const zero = { period: "day", used: 0, limit: 0, count: 1 } as const
  const task = { task: "task_1", taskName: "Digest" }
  expect(stoppedText({ ...zero, channel: "sms" })).toBe("Your SMS limit is 0, so every SMS waits for you.")
  expect(stoppedText({ ...zero, ...task, channel: "sms" })).toBe(
    "The SMS limit of the task Digest is 0, so every SMS it sends waits for you.",
  )
  expect(stoppedText({ ...zero, channel: "mail", used: 4, count: 50 })).toBe(
    "Your mail limit is 0, so every mail waits for you.",
  )
  expect(stoppedText({ ...zero, ...task, channel: "mail" })).toBe(
    "The mail limit of the task Digest is 0, so every mail it sends waits for you.",
  )
})

test("the limits of a task survive the editor", () => {
  const set = { sms: { day: 0 }, mail: { week: 60, month: 200 } }
  expect(limitsOf(limitsDraft(set))).toEqual(set)
  expect(limitsOf(limitsDraft(undefined))).toEqual({ sms: {}, mail: {} })
  const draft = limitsDraft(set)
  draft.mail.day = "many"
  expect(limitsOf(draft)).toBeUndefined()
})

test("every limit has its own setting", () => {
  expect(new Set(CHANNELS.flatMap((c) => PERIODS.map((p) => limitKey(c, p)))).size).toBe(6)
  expect(limitKey("mail", "week")).toBe("approvals.mailWeek")
})
