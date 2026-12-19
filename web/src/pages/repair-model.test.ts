import { expect, test } from "bun:test"
import type { InboxItem } from "../api/api.gen"
import { byApp, byVoiceCode, fixesOf, spokenCode, targetName } from "./repair-model"

function item(id: string, voiceCode: string, status: InboxItem["status"] = "pending"): InboxItem {
  return {
    actions: [],
    allowText: false,
    body: "",
    canAlways: false,
    createdAt: 0,
    id,
    kind: "approval",
    needsYou: true,
    options: [],
    reply: false,
    sender: "",
    senderKey: "",
    source: "agent",
    status,
    thread: [],
    title: id,
    unread: false,
    voiceCode,
  }
}

test("a voice code names exactly one waiting approval or none", () => {
  const items = [item("a", "42"), item("b", "17"), item("c", "42", "allowed")]
  expect(byVoiceCode(items, "42")).toEqual(items[0] as InboxItem)
  expect(byVoiceCode(items, "99")).toBe("none")
  expect(byVoiceCode([...items, item("d", "17")], "17")).toBe("many")
  expect(spokenCode("42")).toBe("4 2")
})

test("a dialog makes only the fixes that change something, and hiding is the only one", () => {
  const now = { name: "", role: "button" }
  expect(fixesOf("com.app", "v:menu", now, { name: "", role: "button", hide: false, phrase: "" })).toEqual([])
  expect(
    fixesOf("com.app", "v:menu", now, { name: " Menu ", role: "image", hide: false, phrase: "open menu" }),
  ).toEqual([
    { package: "com.app", kind: "rename", target: "v:menu", name: "Menu" },
    { package: "com.app", kind: "role", target: "v:menu", role: "image" },
    { package: "com.app", kind: "command", target: "v:menu", phrase: "open menu" },
  ])
  expect(fixesOf("com.app", "v:ad", now, { name: "x", role: "text", hide: true, phrase: "y" })).toEqual([
    { package: "com.app", kind: "hide", target: "v:ad" },
  ])
})

test("a fix's key reads as the element it names", () => {
  expect(targetName("v:com.app:id/send_button")).toBe("send_button")
  expect(targetName("v:com.app:id/item#2")).toBe("item")
  expect(targetName("t:button:Menu")).toBe("Menu")
  expect(targetName("t:button:a:b")).toBe("a:b")
  expect(targetName("b:1,2,3,4")).toBe("b:1,2,3,4")
})

const f = (id: string, pkg: string, at: number) => ({
  id,
  package: pkg,
  kind: "hide" as const,
  target: "v:x",
  createdAt: at,
})

test("fixes group by app", () => {
  expect(
    byApp([f("1", "b.app", 2), f("2", "a.app", 1), f("3", "b.app", 1)]).map(([p, l]) => [p, l.map((x) => x.id)]),
  ).toEqual([
    ["a.app", ["2"]],
    ["b.app", ["3", "1"]],
  ])
})
