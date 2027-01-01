import { afterEach, expect, mock, test } from "bun:test"
import { appPosts } from "../../testing/app-posts"
import { button, byText, click, goTo, mount, until, type Mounted } from "../../testing/dom"
import { Refusal, serve, type Route } from "../../testing/server"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { App } = await import("../../app")

const ME = { person: "per_ben", name: "Ben", email: "", host: "Alex", expires: 2_000_000_000 }
let app: Mounted | undefined
let server: ReturnType<typeof serve> | undefined

afterEach(() => {
  app?.unmount()
  app = undefined
  server?.stop()
  goTo("/")
})

const text = () => document.body.textContent ?? ""
const has = (words: string) => until(() => text().includes(words), words)

function open(routes: Record<string, Route>) {
  goTo("/my-apps/messages")
  server = serve({ "GET /me": () => ME, "GET /me/apps": () => [], ...routes })
  app = mount(<App />)
  return server
}

test("somebody reads what apps wrote to them, which is read then, and asks nothing about others", async () => {
  const list = appPosts().lists.member
  const net = open({
    "GET /me/messages": () => list,
    "POST /me/messages/*/read": (_, { path }) => {
      for (const p of list.items) if (path.includes(p.id)) p.unread = false
    },
    "DELETE /me/messages/apo_added": () => undefined,
  })
  await has("Mealie Forgot Password")
  const links = [...document.querySelectorAll<HTMLAnchorElement>("article a")].map((a) => [
    a.textContent,
    a.href,
    a.rel,
  ])
  expect(links).toEqual([
    ["Open", "https://recipes.example.com/reset-password?token=abc", "noopener noreferrer"],
    ["Open in Immich", "https://photos.example.com/albums/kitchen", "noopener noreferrer"],
  ])
  expect(text()).not.toContain("token=abc")
  await until(() => net.sent("POST", "/me/messages/apo_ben/read").length === 1, "it read")
  expect(net.sent("POST", "/me/messages/apo_added/read")).toEqual([])
  await until(() => !document.querySelector("nav")?.textContent?.includes("1"), "no number beside it")
  expect(byText("article span", "Unread")).toBeDefined()
  expect(net.asked.map((a) => a.path).filter((p) => !p.startsWith("/me"))).toEqual([])
  list.items.find((p) => p.id === "apo_ben")!.unread = true
  await click([...document.querySelectorAll("article button")].findLast((b) => b.textContent === "Delete")!)
  const ask = await until(() => document.querySelector("[role=alertdialog]"), "the question")
  await click([...ask.querySelectorAll("button")].find((b) => b.textContent === "Delete")!)
  await until(() => net.sent("POST", "/me/messages/apo_ben/read").length === 2, "it read when it came again")
})

test("a mail the owner opened says so", async () => {
  const list = appPosts().lists.member
  list.items[0]!.shown = list.items[0]!.at
  open({ "GET /me/messages": () => list })
  await has("Alex opened this mail too.")
  expect(text().split("opened this mail too")).toHaveLength(2)
})

test("a message is deleted after a question", async () => {
  const list = appPosts().lists.member
  list.items.splice(1)
  const net = open({
    "GET /me/messages": () => list,
    "DELETE /me/messages/apo_ben": () => {
      list.items.length = 0
    },
  })
  await click(await button("Delete"))
  const ask = await until(() => document.querySelector("[role=alertdialog]"), "the question")
  expect(net.sent("DELETE", "/me/messages/apo_ben")).toEqual([])
  await click([...ask.querySelectorAll("button")].find((b) => b.textContent === "Delete")!)
  await has("No messages yet")
})

test("a server that does not answer about messages leaves the rest of the page alone", async () => {
  open({ "GET /me/messages": () => new Refusal(501, { code: "not-built" }) })
  await until(() => byText("h1", "Messages"), "the page")
  await until(() => byText("button", "Try again"), "a way to try again")
})
