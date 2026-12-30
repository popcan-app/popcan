import { expect, test } from "bun:test"
import type { TicketFinding, TicketHelp, TicketTalk } from "../../api/api.gen"
import {
  aboutOf,
  draftOf,
  endText,
  entryWords,
  fromDraft,
  newsPath,
  NOTHING,
  partsOf,
  stateWord,
  tooLongBy,
  topicOf,
  topicsToShow,
  whyText,
  withOpened,
  withTopic,
  withVerdict,
} from "./model"

const talk = (ticket: string, unread: number) => ({ ticket, unread }) as TicketTalk
const limits = { active: 2, unanswered: 5, perDay: 3, text: 20 }
const checks: TicketFinding[] = [
  { id: "memory", result: "warn", detail: "2 GB free" },
  { id: "phone", result: "ok", detail: "" },
]

test("a text is counted as the bytes it takes on the way", () => {
  expect(tooLongBy("a".repeat(20), 20)).toBe(0)
  expect(tooLongBy("a".repeat(23), 20)).toBe(3)
  expect(tooLongBy("ж".repeat(11), 20)).toBe(1)
  expect(tooLongBy("\n".repeat(11), 20)).toBe(1)
})

test("everything goes along until it is left out, and nothing of what a check says in detail", () => {
  const tried = withVerdict(withOpened(NOTHING, "restart"), "restart", true)
  expect(aboutOf(partsOf(tried, "1.2", checks))).toEqual({
    version: "1.2",
    articles: ["restart"],
    checks: [
      { id: "memory", result: "warn" },
      { id: "phone", result: "ok" },
    ],
  })
  const less = { ...tried, chosen: { version: false, "article:restart": false, "check:memory": false } }
  expect(aboutOf(partsOf(less, "1.2", checks))).toEqual({ checks: [{ id: "phone", result: "ok" }] })
  expect(aboutOf(partsOf({ ...less, chosen: { ...less.chosen, "check:phone": false } }, "1.2", checks))).toBeUndefined()
})

test("what was left out of a kept draft stays out", () => {
  const tried = fromDraft({ topic: "phone", text: "It is dark", about: { checks: [{ id: "phone", result: "ok" }] } })
  expect(partsOf(tried, "1.2", checks).map((p) => [p.id, p.on])).toEqual([
    ["version", false],
    ["check:memory", false],
    ["check:phone", true],
  ])
  const moved = withTopic(tried, "agents")
  expect(partsOf(moved, "1.2", checks).map((p) => p.on)).toEqual([false, true, true])
  expect(moved.text).toBe("It is dark")
})

test("a draft without anything in it is forgotten", () => {
  expect(draftOf({ ...NOTHING, topic: "phone", text: " \n" }, partsOf(NOTHING, "1.2", []))).toEqual({})
  expect(draftOf({ ...NOTHING, topic: "phone", opened: ["a"] }, [])).toEqual({ topic: "phone", opened: ["a"] })
})

test("an unknown state shows none, and an unknown reason still says that it was not accepted", () => {
  expect(stateWord("other")).toBeUndefined()
  expect(stateWord("later" as TicketTalk["state"])).toBeUndefined()
  expect(entryWords({ status: "refused", why: "unknown" })).toBe("Not accepted. Update Popcan.")
  expect(entryWords({ status: "refused", why: "later" as "kind" })).toBe("Not accepted. Update Popcan.")
  expect(entryWords({ status: "refused", why: "blocked" })).toBe(
    "Not accepted. This popcan.app ID may not write at present.",
  )
  expect(endText({ state: "closed", closedBy: "unknown", closing: false })).toBe("Closed.")
})

test("a reason is said with its number, and popcan.app's own line wins", () => {
  expect(whyText("active", { limits })).toBe("You have 2 open tickets. Close one to write a new one.")
  expect(whyText("mode", { limits, line: "Back on Monday" })).toBe("Back on Monday")
  expect(whyText("mode", { limits })).toBe("Support takes no new tickets now.")
  expect(whyText("too-long", { limits })).toBeUndefined()
})

test("topics that lead nowhere are not shown", () => {
  const topics: TicketHelp["topics"] = [
    { id: "phone", mayWrite: false, why: "mode" },
    { id: "agents", mayWrite: false, why: "mode" },
    { id: "calls", mayWrite: false, why: "day" },
    { id: "payment", mayWrite: true },
  ]
  const articles: TicketHelp["articles"] = [{ id: "a", topic: "phone", title: "A", body: "a" }]
  expect(topicsToShow({ topics, articles }).map((o) => o.id)).toEqual(["phone", "calls", "payment"])
  expect(topicOf("phone")).toBe("phone")
  expect(topicOf("toString")).toBeUndefined()
})

test("news lead into the one ticket that has some, else to the list", () => {
  expect(newsPath({ talks: [talk("a", 0), talk("b", 1)] })).toBe("/help?ticket=b")
  expect(newsPath({ talks: [talk("a", 1), talk("b", 1)] })).toBe("/help")
})
