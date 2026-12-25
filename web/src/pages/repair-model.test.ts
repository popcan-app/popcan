import { expect, test } from "bun:test"
import type { InboxItem } from "../api/api.gen"
import {
  allWaiting,
  byApp,
  byVoiceCode,
  centreOf,
  fixesOf,
  gestureOf,
  siblingsOf,
  spokenCode,
  targetName,
} from "./repair-model"

function item(id: string, voiceCode: string, status: InboxItem["status"] = "pending"): InboxItem {
  return {
    asker: { kind: "agent" },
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

test("a voice code looks past the first page of waiting items", async () => {
  const pages: Record<string, { items: InboxItem[]; next?: string }> = {
    "": { items: [item("a", "11")], next: "p2" },
    p2: { items: [item("b", "42")], next: "p3" },
    p3: { items: [item("c", "17")] },
  }
  const seen: string[] = []
  const all = await allWaiting(async (cursor) => {
    seen.push(cursor ?? "")
    return { counts: {} as never, ...pages[cursor ?? ""]! }
  })
  expect(seen).toEqual(["", "p2", "p3"])
  expect(byVoiceCode(all, "42")).toEqual(item("b", "42"))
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

test("a dialog groups siblings under the name and binds a command to a touch", () => {
  const now = { name: "Like", role: "button" }
  expect(
    fixesOf("com.app", "v:like", now, {
      name: "Like, 12",
      role: "button",
      hide: false,
      phrase: "",
      group: ["v:count", "v:like"],
    }),
  ).toEqual([{ package: "com.app", kind: "group", targets: ["v:like", "v:count"], name: "Like, 12" }])
  expect(
    fixesOf("com.app", "v:like", now, {
      name: "Like",
      role: "button",
      hide: false,
      phrase: "next page",
      action: "swipe",
      x: 50,
      y: 80,
      way: "up",
    }),
  ).toEqual([
    {
      package: "com.app",
      kind: "command",
      phrase: "next page",
      gesture: { kind: "swipe", x: 0.5, y: 0.8, x2: 0.5, y2: 0.5 },
    },
  ])
  expect(gestureOf("tap", 120, -5, "left")).toEqual({ kind: "tap", x: 1, y: 0 })
  expect(gestureOf("swipe", 10, 50, "left")).toEqual({ kind: "swipe", x: 0.1, y: 0.5, x2: 0, y2: 0.5 })
})

test("an element's siblings and centre come from the screen", () => {
  const windows = [
    {
      id: "w1",
      kind: "app" as const,
      nodes: [
        {
          id: "root",
          role: "pane" as const,
          bounds: [0, 0, 1000, 2000] as const,
          children: [
            { id: "a", role: "button" as const, name: "A", bounds: [0, 0, 500, 200] as const },
            { id: "b", role: "text" as const, name: "B" },
          ],
        },
      ],
    },
  ]
  expect(siblingsOf(windows, "a").map((n) => n.id)).toEqual(["b"])
  expect(siblingsOf(windows, "missing")).toEqual([])
  expect(centreOf(windows, windows[0]!.nodes[0]!.children[0]!)).toEqual({ x: 25, y: 5 })
  expect(centreOf(windows, windows[0]!.nodes[0]!.children[1]!)).toBeUndefined()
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
