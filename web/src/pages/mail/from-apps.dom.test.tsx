import { afterEach, expect, mock, test } from "bun:test"
import type { AppPost } from "../../api/api.gen"
import { appPosts } from "../../testing/app-posts"
import { click, resize, until, type Mounted } from "../../testing/dom"
import { holding, named, openPage, restore, serve, setNarrow, type Sent } from "../../testing/page"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { default: Mail } = await import("./index")

const { lists, posts, pages } = appPosts()
let app: Mounted | undefined
let sent: Sent[] = []

afterEach(() => {
  app?.unmount()
  app = undefined
  resize(1280)
  restore()
})

const text = () => document.body.textContent ?? ""
const has = (words: string) => until(() => text().includes(words), words)
const tab = () => until(() => holding("From your apps", "[role=tab], [role=radio], button"), "the tab")
const to = (path: string) => sent.filter((s) => s.path === path)

async function open(more: Parameters<typeof serve>[0] = {}, path = "/mail") {
  sent = serve({
    "/mail/accounts": { items: [] },
    "/codes": { items: [] },
    "/app-posts": lists.mail,
    ...Object.fromEntries(Object.values(posts).map((p) => [`/app-posts/${p.id}`, p])),
    "/app-posts/apo_ben": posts.person,
    "/app-posts/apo_stranger": posts.unknown,
    "/server-apps/nextcloud/messages": pages.working,
    ...more,
  })
  app = await openPage(path, Mail)
}

test("the tab is there once an app wrote a mail, with a mailbox or without", async () => {
  await open({ "/app-posts": lists.empty })
  await has("Set")
  await new Promise((done) => setTimeout(done, 30))
  expect(text()).not.toContain("From your apps")
  app?.unmount()
  await open()
  await click(await tab())
  await has("Nextcloud password reset")
})

test("the list says for whom each mail is, and marks a code or a link only in one's own", async () => {
  await open()
  await click(await tab())
  await has("For Ben")
  expect(holding("For Ben")?.textContent).toContain("Ben can read it on their own page.")
  expect(holding("For somebody who is not in Popcan")?.textContent).toContain("It was not sent on.")
  expect(text()).not.toContain("martin@example.com")
  const tags = [...document.querySelectorAll("li [data-slot=tag]")].map((e) => e.textContent)
  expect(tags).toEqual(["Code", "Link"])
})

test("opening one's own mail marks it as read, and its link and how long it stays are there", async () => {
  await open()
  await click(await tab())
  await click(await until(() => holding("Nextcloud password reset"), "the mail"))
  await has("Link to your Nextcloud")
  await until(() => to("/app-posts/apo_reset/read").length === 1, "it read")
  expect((named("Open", "a") as HTMLAnchorElement).href).toBe(posts.reset.link!.url)
  expect(text()).toContain("Open it only if you asked for a new password.")
  expect(text()).toContain("Popcan keeps this mail for 90 days. It did not leave your server.")
})

test("a mail for somebody else opens only after a question, and the words go with the page", async () => {
  await open({
    "/app-posts/apo_ben": { ...posts.person, unread: true },
    "POST /app-posts/apo_ben/show": posts.personShown,
  })
  await click(await tab())
  await click(await until(() => holding("For Ben"), "the mail"))
  await has("The text is hidden from you")
  expect(to("/app-posts/apo_ben/read")).toEqual([])
  await click(named("Show anyway")!)
  const ask = await until(() => document.querySelector("[role=alertdialog]"), "the question")
  expect(ask.textContent).toContain("Ben can see that too")
  expect(to("/app-posts/apo_ben/show")).toEqual([])
  await click(named("Show anyway", "button", ask)!)
  await has("Mealie Forgot Password")
  expect(text()).toContain("and Ben can see it")
  expect(to("/app-posts/apo_ben/show")).toHaveLength(1)
  expect(to("/app-posts/apo_ben/read")).toEqual([])
  await click(await until(() => holding("New media"), "another mail"))
  await has("Check it out!")
  await click(await until(() => holding("For Ben"), "the mail again"))
  await has("The text is hidden from you")
  expect(text()).not.toContain("Mealie Forgot Password")
})

test("the owner says whose an unknown address is", async () => {
  const given: AppPost = { ...posts.unknown, for: { who: "person", person: "per_anna", name: "Anna" } }
  await open({ "POST /app-posts/apo_stranger/whose": given })
  await click(await tab())
  await click(await until(() => holding("For somebody who"), "the mail"))
  await has("For martin@example.com")
  await click(named("Choose whose it is")!)
  const ask = await until(() => document.querySelector("[role=dialog]"), "the people")
  expect(ask.textContent).toContain("later ones from Nextcloud to martin@example.com")
  const anna = await until(() => holding("Anna", "[role=radio]", ask) ?? named("Anna", "[role=radio]", ask), "Anna")
  expect((named("Give it to them", "button", ask) as HTMLButtonElement).disabled).toBe(true)
  await click(anna)
  await click(await until(() => named("Give it to them", "button:not(:disabled)", ask), "the yes"))
  await has("For Anna")
  expect(to("/app-posts/apo_stranger/whose").map((s) => s.body)).toEqual([{ person: "per_anna" }])
})

test("the owner can take a mail of an unknown address as their own", async () => {
  await open({ "POST /app-posts/apo_stranger/whose": { ...posts.unknownShown, for: { who: "you" } } })
  await click(await tab())
  await click(await until(() => holding("For somebody who"), "the mail"))
  await click(await until(() => named("Choose whose it is"), "the button"))
  const you = await until(() => document.querySelector("[role=dialog] [role=radio]"), "the owner first")
  await click(you)
  await click(await until(() => named("Give it to them", "button:not(:disabled)"), "the yes"))
  await has("Lena shared Plans with you")
  expect(to("/app-posts/apo_stranger/whose").map((s) => s.body)).toEqual([{ person: "" }])
})

test("a mail is deleted after a question, and a narrow screen goes back to the list", async () => {
  setNarrow(true)
  resize(390)
  await open({ "DELETE /app-posts/apo_album": () => new Response(null, { status: 204 }) })
  await click(await tab())
  await click(await until(() => holding("New media"), "the mail"))
  await until(() => document.querySelector("h1")?.textContent === "Immich", "the app as the title")
  await click(await until(() => named("Delete"), "the button"))
  const ask = await until(() => document.querySelector("[role=alertdialog]"), "the question")
  expect(sent.filter((s) => s.method === "DELETE")).toEqual([])
  await click(named("Delete", "button", ask)!)
  await until(() => document.querySelector("h1")?.textContent === "Mail", "the list")
})

test("the Inbox leads to one mail here", async () => {
  await open({}, "/mail?post=apo_stranger")
  await has("For martin@example.com")
  expect(holding("For somebody who")?.getAttribute("aria-current")).toBe("true")
})
