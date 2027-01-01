import { afterEach, expect, mock, test } from "bun:test"
import type { AppPost, InboxItem, InboxPosts } from "../../api/api.gen"
import { appPosts } from "../../testing/app-posts"
import { click, until, type Mounted } from "../../testing/dom"
import { holding, named, openPage, restore, serve, type Sent } from "../../testing/page"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { default: Inbox } = await import("./index")

const now = Math.floor(Date.now() / 1000)
const { rows, posts, lists, pages } = appPosts()

const item = (of: InboxPosts, sender: string): InboxItem => ({
  id: `inb_${of.app}`,
  kind: "message",
  status: "open",
  source: "app",
  sender,
  senderKey: `server:${of.app}`,
  title: "Written by the server",
  body: "",
  createdAt: now,
  actions: [],
  options: [],
  thread: [],
  allowText: false,
  canAlways: false,
  needsYou: false,
  reply: false,
  unread: false,
  asker: { kind: "system" },
  posts: of,
})
const today = (p: InboxPosts): InboxPosts => ({ ...p, last: p.last.map((l) => ({ ...l, at: now })) })

const tag = (name: string) => holding(name)?.querySelector("[data-slot=tag]")?.textContent

let app: Mounted | undefined
let sent: Sent[] = []

afterEach(() => {
  app?.unmount()
  app = undefined
  restore()
})

const text = () => document.body.textContent ?? ""
const has = (words: string) => until(() => text().includes(words), words)

async function open(items: InboxItem[], path = "/inbox", more: Parameters<typeof serve>[0] = {}) {
  const asked: string[] = []
  sent = serve({
    "/inbox": { items, counts: { needs: 0, unread: 0, all: items.length } },
    ...Object.fromEntries(items.map((i) => [`/inbox/${i.id}`, i])),
    "/app-posts": (_: Sent, url: URL) => {
      asked.push(url.search)
      return url.searchParams.has("day") ? lists.day : { items: [], count: 0, leftOut: 0 }
    },
    ...Object.fromEntries(Object.values(posts).map((p) => [`/app-posts/${p.id}`, p])),
    "/server-apps/immich/messages": pages.working,
    "/server-apps/films-and-series/messages": pages.off,
    ...more,
  })
  app = await openPage(path, Inbox)
  return asked
}

test("an app has one row a day with its last three, and says how many were only counted", async () => {
  await open([
    item(today(rows.gathered), "Films and series"),
    item(rows.many, "Weather station"),
    item({ ...rows.gathered, app: "old", last: rows.gathered.last.map((l) => ({ ...l, at: now - 300_000 })) }, "Old"),
  ])
  await has("6 messages")
  const films = holding("Films and series")?.textContent
  for (const words of ["1x04 - The Ferry", "1x03 - Low Tide", "Harbour Lights", "3 more from today"])
    expect(films).toContain(words)
  expect(films).not.toContain("Written by the server")
  const wind = holding("Weather station")?.textContent
  expect(wind).toContain("212 messages")
  expect(wind).toContain("It wrote so often that 92 were only counted.")
  expect(wind).toContain("See the 120 that were kept")
  expect(wind).not.toContain("more from")
  expect(holding("Old")?.textContent).toContain("3 more from that day")
})

test("an important message, a code and a link are marked, and an app on the phone is told from one on the server", async () => {
  await open([
    item(rows.important, "Audiobookshelf"),
    item(rows.code, "Vaultwarden"),
    item(rows.reset, "Nextcloud"),
    {
      ...item(rows.single, "City Bank"),
      id: "inb_bank",
      kind: "notification",
      posts: undefined,
      title: "Card payment",
    },
  ])
  await has("Backup failed")
  expect([tag("Audiobookshelf"), tag("Vaultwarden"), tag("Nextcloud"), tag("City Bank")]).toEqual([
    "Important",
    "Code",
    "Link",
    undefined,
  ])
  expect(holding("City Bank")?.textContent).toContain("City Bank on the phone")
  expect(holding("Audiobookshelf")?.textContent).not.toContain("on the phone")
  expect(text()).not.toContain("482913")
})

test("one message opens with its link, and leads to where it is changed", async () => {
  const earlier = { ...posts.mail, id: "apo_old", title: "New kitchen", at: posts.mail.at - 90_000 }
  const list = { items: [posts.mail, posts.person, earlier], count: 0, leftOut: 0 }
  await open([item(rows.single, "Immich")], "/inbox/inb_immich", { "/app-posts": list })
  await has("Check it out!")
  const link = await until(() => document.querySelector<HTMLAnchorElement>("article a"), "the link")
  expect(link.textContent).toBe("Open in Immich")
  expect([link.href, link.target, link.rel]).toEqual([
    "https://photos.example.com/albums/summer",
    "_blank",
    "noopener noreferrer",
  ])
  expect(text()).toContain("Opens photos.example.com/albums/summer")
  await has("Earlier from Immich")
  const before = document.querySelector("section[aria-label='Earlier from Immich']")
  expect([...before!.querySelectorAll("li")].map((l) => l.querySelector("span")?.textContent)).toEqual(["New kitchen"])
  await has("They come to your Inbox and to your phone.")
  await click(named("Change for Immich")!)
  expect(location.pathname + location.hash).toBe("/apps/server/app/immich#messages")
})

test("several of a day open as one list", async () => {
  const asked = await open([item(rows.gathered, "Films and series")], "/inbox/inb_films-and-series")
  await has("Health Check Failure")
  expect(asked).toContain("?app=films-and-series&day=2027-01-01")
  expect(document.querySelectorAll("ul[aria-label='Films and series'] > li")).toHaveLength(6)
  await has("New ones do not come to your Inbox.")
  expect(named("Mark as done")).toBeDefined()
})

test("a link elsewhere is only text", async () => {
  const memos = { ...rows.single, app: "memos", last: [{ id: "apo_foreign", title: "x", text: "", at: now }] }
  await open([item(memos, "Memos")], "/inbox/inb_memos")
  await has("This link does not lead to Memos, so Popcan does not open it:")
  expect(text()).toContain("https://memos.example.net:8443/pay")
  expect(document.querySelectorAll("a[href*='memos.example.net']")).toHaveLength(0)
  expect(text()).toContain("This is about a payment.")
})

test("a mail for a stranger says for whom it was and nothing else", async () => {
  const row = {
    ...rows.single,
    app: "nextcloud",
    post: "apo_stranger",
    last: [{ id: "apo_stranger", title: "", text: "", at: now }],
  }
  await open([item(row, "Nextcloud")], "/inbox/inb_nextcloud", { "/app-posts/apo_stranger": posts.unknown })
  await has("For martin@example.com")
  expect(holding("No subject")).toBeDefined()
  expect(text()).toContain("It was not sent on, even if Nextcloud says so.")
  expect(named("Show anyway")).toBeDefined()
})

test("a message that was deleted meanwhile says so, and its row can still be put away", async () => {
  await open([item({ ...rows.single, post: "apo_gone" }, "Immich")], "/inbox/inb_immich")
  await has("This message is no longer here")
  await click(named("Mark as done")!)
  await until(() => sent.some((s) => s.path === "/inbox/inb_immich/done"), "the row put away")
})

test("a very long text is opened on request", async () => {
  const long: AppPost = { ...posts.mail, text: `${"word ".repeat(400)}the end` }
  await open([item(rows.single, "Immich")], "/inbox/inb_immich", { [`/app-posts/${long.id}`]: long })
  await has("word word")
  expect(text()).not.toContain("the end")
  await click(named("Show all of it")!)
  await has("the end")
})

test("a mail to a stranger in a row of several names the address, and is opened under Mail", async () => {
  const last = [{ id: "apo_stranger", title: "", text: "", at: now, to: "martin@example.com" }, ...rows.gathered.last]
  const gathered = { ...rows.gathered, app: "nextcloud", last: last.slice(0, 3) }
  const alone = { ...rows.single, app: "other", last: last.slice(0, 1) }
  const day = { items: [posts.unknown, posts.person, posts.mail], count: 6, leftOut: 0 }
  await open([item(gathered, "Nextcloud"), item(alone, "Other")], "/inbox/inb_nextcloud", { "/app-posts": day })
  await has("Look at this mail")
  expect(holding("Nextcloud")?.textContent).toContain("Mail for martin@example.com")
  expect(holding("Other")?.textContent).toContain("Mail for martin@example.comIt was not sent on.")
  expect(text()).not.toContain("Ben")
  await click(named("Look at this mail")!)
  expect(location.pathname + location.search).toBe("/mail?post=apo_stranger")
})
