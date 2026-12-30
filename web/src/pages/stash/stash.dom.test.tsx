import { afterEach, beforeEach, expect, test } from "bun:test"
import type { StashEntry, StashSummary } from "../../api/api.gen"
import { click, mount, settle, until, type Mounted } from "../../testing/dom"

Reflect.deleteProperty(Element.prototype, "animate")
const { t } = await import("../../i18n")
const { match, useLocation } = await import("../../lib/router")
const { StatusProvider } = await import("../../shell/status")
const { default: Stash } = await import("./index")

const summary = (over: Partial<StashSummary>): StashSummary => ({
  id: "s1",
  kind: "login",
  name: "Corner Shop",
  slug: "corner-shop",
  username: "alex",
  access: "ask",
  password: true,
  code: false,
  passkeys: 0,
  isRef: false,
  by: { kind: "you" },
  updatedAt: 100,
  ...over,
})

const entry = (over: Partial<StashEntry>): StashEntry => ({
  ...summary({}),
  version: 1,
  keys: [],
  note: "",
  meta: {},
  sites: ["shop.example"],
  apps: [],
  createdAt: 100,
  hasValue: true,
  history: [],
  changes: 0,
  skills: [],
  services: [],
  ...over,
})

const side = (id: string, name: string) => ({ ...summary({ id, name }), sites: ["shop.example"], apps: [] })

const was = (id: string) => ({ id, at: 100, actor: { kind: "mcp", name: "Scout" }, parts: ["password"] })

interface Sent {
  method: string
  path: string
  kind: string | null
  body: unknown
}
type Answer = (sent: Sent) => { status?: number; body?: unknown }

let answers: Record<string, Answer>
let sent: Sent[]
let app: Mounted | undefined
const realFetch = globalThis.fetch

const list = (items: readonly StashSummary[]) => ({ items, counts: {}, total: items.length })

const wide = (width: number) =>
  (window as unknown as { happyDOM: { setViewport: (v: { width: number }) => void } }).happyDOM.setViewport({ width })

beforeEach(() => {
  sent = []
  wide(1440)
  history.replaceState(null, "", "/stash")
  answers = {
    "GET /api/v1/agreements": () => ({
      body: { services: [], consents: [{ id: "stash", version: 1, text: "stashV1" }] },
    }),
    "GET /api/v1/stash": ({ kind }) => ({ body: list(kind && kind !== "login" ? [] : [summary({})]) }),
    "GET /api/v1/stash/s1": () => ({ body: entry({}) }),
    "GET /api/v1/stash/s1/earlier": () => ({ body: { items: [] } }),
    "GET /api/v1/stash-alike": () => ({ body: { pairs: [] } }),
    "GET /api/v1/stash-deleted": () => ({ body: { items: [] } }),
    "GET /api/v1/stash-slots": () => ({ body: { slots: [] } }),
    "GET /api/v1/apps/workspaces": () => ({ body: { apps: [] } }),
  }
  globalThis.fetch = ((input: RequestInfo | URL, init?: RequestInit) => {
    const { pathname, searchParams } = new URL(input instanceof Request ? input.url : input, "http://localhost")
    const one = {
      method: init?.method ?? "GET",
      path: pathname,
      kind: searchParams.get("kind"),
      body: typeof init?.body === "string" ? (JSON.parse(init.body) as unknown) : undefined,
    }
    sent.push(one)
    const answer = answers[`${one.method} ${pathname}`]?.(one) ?? { status: 404, body: { detail: "not here" } }
    return Promise.resolve(
      new Response(answer.body === undefined ? null : JSON.stringify(answer.body), {
        status: answer.status ?? (answer.body === undefined ? 204 : 200),
        headers: { "Content-Type": "application/json" },
      }),
    )
  }) as typeof fetch
})

afterEach(() => {
  app?.unmount()
  app = undefined
  globalThis.fetch = realFetch
})

function Here() {
  const found = match("/stash", useLocation())
  return <StatusProvider>{found && <Stash match={found} />}</StatusProvider>
}

const start = () => {
  app = mount(<Here />)
}
const all = (selector: string) => [...document.querySelectorAll<HTMLElement>(selector)]
const button = (name: string) =>
  until(
    () =>
      all("button, [role=menuitem], [role=radio]").find(
        (b) => (b.getAttribute("aria-label") ?? b.textContent ?? "").trim() === name,
      ),
    `the button ${name}`,
  )
const press = async (name: string) => click(await button(name))
const text = () => document.body.textContent ?? ""
const shows = (what: string) => until(() => text().includes(what), what)
const made = (method: string, path: string) => sent.filter((s) => s.method === method && s.path === path)
const row = (name: string) =>
  until(() => all("ul[aria-label] button").find((b) => b.textContent?.includes(name)), `the row ${name}`)
const view = () => document.querySelector("[data-slot=phone-layout]")?.getAttribute("data-view")
const labelled = (name: string) =>
  until(() => {
    const label = all("label").find((l) => l.textContent?.trim() === name) as HTMLLabelElement | undefined
    return label?.htmlFor
      ? document.querySelector<HTMLInputElement>(`#${CSS.escape(label.htmlFor)}`)
      : label?.querySelector<HTMLInputElement>("input, textarea")
  }, `the field ${name}`)

async function type(field: HTMLInputElement | HTMLTextAreaElement, value: string) {
  const proto = field instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype
  Object.getOwnPropertyDescriptor(proto, "value")?.set?.call(field, value)
  field.dispatchEvent(new Event("input", { bubbles: true }))
  await settle()
}

const open = async () => {
  start()
  await click(await row("Corner Shop"))
  await until(() => all("h2").some((h) => h.textContent === "Corner Shop"), "the item")
}

test("the consent comes first and nothing of Stash is asked for before it", async () => {
  let pending = true
  answers["GET /api/v1/agreements"] = () => ({
    body: { services: [], consents: [{ id: "stash", version: 3, text: "stashV1", pending }] },
  })
  answers["POST /api/v1/agreements"] = () => {
    pending = false
    return { body: { services: [], consents: [] } }
  }
  start()
  await shows(t("stash.consentV1.title"))
  expect(sent.some((s) => s.path.startsWith("/api/v1/stash"))).toBe(false)
  const go = await button(t("stash.consent.open"))
  expect((go as HTMLButtonElement).disabled).toBe(true)
  await press(t("stash.consent.why"))
  await shows(t("stash.safety.never.title"))
  await press(t("common.action.close"))
  await click(await until(() => document.querySelector("[role=checkbox]"), "the box"))
  await press(t("stash.consent.open"))
  await row("Corner Shop")
  expect(sent.find((s) => s.path === "/api/v1/agreements" && s.method !== "GET")?.body).toEqual({
    consents: [{ id: "stash", version: 3 }],
  })
})

test("words this page does not know ask for a new page instead of a consent", async () => {
  answers["GET /api/v1/agreements"] = () => ({
    body: { services: [], consents: [{ id: "stash", version: 9, text: "stashV9", pending: true }] },
  })
  start()
  await shows(t("stash.consent.old"))
  expect(document.querySelector("[role=checkbox]")).toBeNull()
})

test("a wide page keeps the list beside the item, a narrow one shows one at a time", async () => {
  await open()
  expect(view()).toBe("detail")
  expect(document.querySelector("[data-slot=phone-layout]")?.getAttribute("data-mode")).toBe("wide")
  app?.unmount()
  wide(390)
  start()
  await row("Corner Shop")
  expect(view()).toBe("list")
  expect(document.querySelector("[data-slot=phone-layout]")?.getAttribute("data-mode")).toBe("narrow")
  await click(await row("Corner Shop"))
  await until(() => view() === "detail", "the item")
})

test("a password is fetched only when the owner asks, and leaves the page when it is hidden", async () => {
  answers["POST /api/v1/stash/s1/reveal"] = () => ({ body: { value: "hunter-two", resolved: true } })
  await open()
  expect(made("POST", "/api/v1/stash/s1/reveal")).toHaveLength(0)
  const label = t("stash.field.password")
  await press(t("stash.show.field", { label }))
  await shows("hunter-two")
  await press(t("stash.hide.field", { label }))
  await until(() => !text().includes("hunter-two"), "the hidden password")
})

test("a one-time code is asked for with a button", async () => {
  answers["GET /api/v1/stash/s1"] = () => ({ body: entry({ code: true }) })
  answers["POST /api/v1/stash/s1/otp"] = () => ({
    body: { code: "123456", issuedAt: Math.floor(Date.now() / 1000), period: 30 },
  })
  await open()
  expect(made("POST", "/api/v1/stash/s1/otp")).toHaveLength(0)
  await press(t("stash.code.show"))
  await until(() => text().replace(/\s/g, "").includes("123456"), "the code")
})

test("who may use it is saved at once, against the version on the page", async () => {
  answers["PUT /api/v1/stash/s1"] = () => ({ body: entry({ access: "me", version: 2 }) })
  await open()
  const only = await until(
    () => all("[role=radio]").find((r) => r.getAttribute("value") === "me"),
    "the choice Only me",
  )
  await click(only)
  await until(() => only.getAttribute("aria-checked") === "true", "the new choice")
  expect(made("PUT", "/api/v1/stash/s1")[0]?.body).toMatchObject({ access: "me", version: 1, sites: ["shop.example"] })
})

test("an edit over a newer version is not lost and is saved against that version", async () => {
  let now = entry({})
  answers["GET /api/v1/stash/s1"] = () => ({ body: now })
  answers["PUT /api/v1/stash/s1"] = ({ body }) => {
    const edit = body as { version: number; name: string }
    if (edit.version !== now.version) return { status: 412, body: { detail: "changed" } }
    now = entry({ ...now, name: edit.name, version: now.version + 1 })
    return { body: now }
  }
  await open()
  await press(t("common.action.edit"))
  await type(await labelled(t("stash.form.name")), "My shop")
  now = entry({
    version: 5,
    note: "theirs",
    history: [{ id: 1, at: 100, change: "edit", summary: "Edited", actor: { kind: "agent", name: "Scout" } }],
  })
  await press(t("common.action.save"))
  await shows(t("stash.stale.title"))
  expect(text()).toContain("Scout")
  expect((await labelled(t("stash.form.name"))).value).toBe("My shop")
  await press(t("common.action.save"))
  await shows(t("stash.said.saved"))
  expect(made("PUT", "/api/v1/stash/s1").at(-1)?.body).toMatchObject({ version: 5, name: "My shop", note: "theirs" })
})

test("a note that was only looked at is not sent again, and never over a newer text", async () => {
  let now = entry({ kind: "note", name: "Garage", version: 1 })
  answers["GET /api/v1/stash"] = () => ({ body: list([summary({ kind: "note", name: "Garage" })]) })
  answers["GET /api/v1/stash/s1"] = () => ({ body: now })
  answers["POST /api/v1/stash/s1/reveal"] = () => ({ body: { value: "old text", resolved: true } })
  answers["PUT /api/v1/stash/s1"] = ({ body }) =>
    (body as { version: number }).version === now.version
      ? { body: { ...now, version: now.version + 1 } }
      : { status: 412, body: { detail: "changed" } }
  start()
  await click(await row("Garage"))
  await press(t("common.action.edit"))
  await press(t("stash.form.showText"))
  await until(() => document.querySelector("textarea")?.value === "old text", "the text")
  now = { ...now, version: 2 }
  await press(t("common.action.save"))
  await shows(t("stash.stale.title"))
  expect(document.querySelector("textarea")?.value).toBe("")
  await press(t("common.action.save"))
  await shows(t("stash.said.saved"))
  for (const { body } of made("PUT", "/api/v1/stash/s1")) expect(body).not.toHaveProperty("value")
})

test("a rule the owner chose later is not put down to a joined login", async () => {
  answers["GET /api/v1/stash/s1"] = () => ({
    body: entry({ access: "me", parts: [{ id: "p1", name: "Old shop", access: "ask", joinedAt: 0, stricter: true }] }),
  })
  await open()
  await shows(t("stash.parts.joined"))
  expect(text()).not.toContain(t("stash.access.sinceMe", { name: "Old shop" }))
})

test("what uses an item is up to date after its rule was changed", async () => {
  let skills: string[] = []
  let now = entry({})
  const slot = {
    key: "shop",
    profile: 0,
    kind: "account",
    title: "Shop account",
    fields: [],
    apps: [],
    sites: [],
    skills: ["Find a train"],
    updatedAt: 0,
  }
  answers["GET /api/v1/stash/s1"] = () => ({ body: { ...now, skills } })
  answers["PUT /api/v1/stash/s1"] = () => {
    now = entry({ access: "me", version: 2 })
    return { body: now }
  }
  answers["GET /api/v1/stash-slots"] = () => ({
    body: { slots: [skills.length > 0 ? { ...slot, entry: summary({}) } : slot] },
  })
  answers["PUT /api/v1/stash-slots/shop"] = () => {
    skills = ["Find a train"]
    return { body: {} }
  }
  await open()
  await click(await until(() => all("[role=radio]").find((r) => r.getAttribute("value") === "me"), "Only me"))
  await until(() => made("PUT", "/api/v1/stash/s1").length === 1, "the change")
  await click(
    await until(() => all("button").find((b) => b.textContent?.includes(t("stash.slots.choose"))), "the notice"),
  )
  await click(await until(() => document.querySelector<HTMLElement>("[role=combobox]:not([disabled])"), "the slot"))
  const login = await until(() => all("[role=option]").find((o) => o.textContent?.includes("Corner Shop")), "the login")
  login.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true }))
  await until(() => sent.some((s) => s.method === "PUT" && s.path !== "/api/v1/stash/s1"), "the link")
  await press(t("common.action.done"))
  await press(t("stash.more.of", { name: "Corner Shop" }))
  await press(t("common.action.delete"))
  await shows(t("stash.delete.users", { names: "Find a train", count: 1 }))
})

test("a new card asks for the number, and for a tick about the risk", async () => {
  answers["POST /api/v1/stash"] = () => ({ status: 201, body: entry({ id: "c1", kind: "card", name: "Prepaid" }) })
  start()
  await press(t("common.action.add"))
  await press(t("stash.kind.card"))
  await type(await labelled(t("stash.form.nameInStash")), "Prepaid")
  await press(t("common.action.save"))
  await shows(t("stash.risk.tick"))
  expect(text()).toContain(t("stash.form.badNumber"))
  expect(made("POST", "/api/v1/stash")).toHaveLength(0)
  await type(await labelled(t("stash.card.number")), "4111 1111 1111 1111")
  await click(await until(() => document.querySelector("form [role=checkbox]"), "the tick"))
  await press(t("common.action.save"))
  await until(() => made("POST", "/api/v1/stash").length === 1, "the new card")
  expect(made("POST", "/api/v1/stash")[0]?.body).toMatchObject({
    kind: "card",
    name: "Prepaid",
    value: "4111 1111 1111 1111",
    access: "ask",
  })
})

test("two logins with different passwords are joined only after a choice", async () => {
  const pair = {
    into: side("s1", "Corner Shop"),
    from: side("s2", "shop.example"),
    place: "shop.example",
    differs: ["password"],
  }
  let pairs = [pair]
  answers["GET /api/v1/stash-alike"] = () => ({ body: { pairs } })
  answers["POST /api/v1/stash/s2/join"] = () => {
    pairs = []
    return { body: entry({ id: "s2" }) }
  }
  answers["GET /api/v1/stash/s2"] = () => ({ body: entry({ id: "s2" }) })
  start()
  await click(
    await until(() => all("button").find((b) => b.textContent?.includes(t("stash.join.review"))), "the notice"),
  )
  const join = (await button(t("stash.join.action"))) as HTMLButtonElement
  expect(join.disabled).toBe(true)
  await click(await until(() => all("[role=radio]").find((r) => r.getAttribute("value") === "s2"), "the second login"))
  await click(join)
  await shows(t("stash.join.joined", { count: 1 }))
  expect(made("POST", "/api/v1/stash/s2/join")[0]?.body).toEqual({ from: "s1", keep: true, name: "shop.example" })
})

test("logins that are too much together say so", async () => {
  answers["GET /api/v1/stash-alike"] = () => ({
    body: {
      pairs: [{ into: side("s1", "A"), from: side("s2", "B"), place: "x", differs: [], cannot: "too-many-sites" }],
    },
  })
  start()
  await click(
    await until(() => all("button").find((b) => b.textContent?.includes(t("stash.join.review"))), "the notice"),
  )
  await shows(t("stash.join.cannot.sites"))
  expect(((await button(t("stash.join.action"))) as HTMLButtonElement).disabled).toBe(true)
})

test("a deleted item can be taken back at once, and says which skills must choose again", async () => {
  let there = true
  answers["GET /api/v1/stash/s1"] = () => ({ body: entry({ skills: ["Find a train"] }) })
  answers["GET /api/v1/stash"] = () => ({ body: list(there ? [summary({})] : [summary({ id: "s9", name: "Other" })]) })
  answers["DELETE /api/v1/stash/s1"] = () => {
    there = false
    return {}
  }
  answers["POST /api/v1/stash-deleted/s1/restore"] = () => {
    there = true
    return { body: entry({}) }
  }
  await open()
  await press(t("stash.more.of", { name: "Corner Shop" }))
  await press(t("common.action.delete"))
  await shows(t("stash.delete.users", { names: "Find a train", count: 1 }))
  await press(t("common.action.delete"))
  await shows(t("stash.said.deleted", { name: "Corner Shop" }))
  await press(t("stash.said.undo"))
  await shows(t("stash.said.backSkills", { name: "Corner Shop", skills: "Find a train", count: 1 }))
})

test("a password somebody replaced is shown only on request and can be brought back or deleted", async () => {
  let items = [was("was_1"), was("was_2")]
  let now = entry({ version: 2 })
  answers["GET /api/v1/stash/s1"] = () => ({ body: now })
  answers["GET /api/v1/stash/s1/earlier"] = () => ({ body: { items } })
  answers["POST /api/v1/stash/s1/earlier/was_1/reveal"] = () => ({ body: { value: "hunter-one", resolved: true } })
  answers["POST /api/v1/stash/s1/earlier/was_1/restore"] = () => {
    items = [was("was_2")]
    now = entry({ version: 3 })
    return { body: now }
  }
  answers["DELETE /api/v1/stash/s1/earlier/was_2"] = () => {
    items = []
    return {}
  }
  await open()
  await shows(t("stash.earlier.title"))
  const rows = () => all(`ul[aria-label="${t("stash.earlier.title")}"] > li`)
  expect(rows()).toHaveLength(2)
  expect(rows()[0]?.textContent).toContain("Scout")
  expect(sent.some((s) => s.path.endsWith("/reveal"))).toBe(false)
  const label = t("stash.field.password")
  const inFirst = (name: string) =>
    until(
      () => [...(rows()[0]?.querySelectorAll("button") ?? [])].find((b) => b.getAttribute("aria-label") === name),
      name,
    )
  await click(await inFirst(t("stash.show.field", { label })))
  await shows("hunter-one")
  expect(made("POST", "/api/v1/stash/s1/reveal")).toHaveLength(0)
  await click(await inFirst(t("stash.earlier.backName", { label })))
  await shows(t("stash.said.earlierBack"))
  await until(() => rows().length === 1, "the other one")
  expect(text()).not.toContain("hunter-one")
  await click(await inFirst(t("stash.more.of", { name: label })))
  await press(t("stash.purge.action"))
  await shows(t("stash.earlier.forget", { label }))
  expect(sent.some((s) => s.method === "DELETE")).toBe(false)
  await press(t("stash.purge.action"))
  await until(() => !text().includes(t("stash.earlier.title")), "no earlier values")
  expect(made("DELETE", "/api/v1/stash/s1/earlier/was_2")).toHaveLength(1)
})

test("deleting for good asks first", async () => {
  const gone = { ...summary({}), deletedAt: 100, goneAt: Math.floor(Date.now() / 1000) + 86_400 * 3 }
  let items = [gone]
  answers["GET /api/v1/stash-deleted"] = () => ({ body: { items } })
  answers["DELETE /api/v1/stash-deleted/s1"] = () => {
    items = []
    return {}
  }
  start()
  await click(
    await until(() => all("button").find((b) => b.textContent?.startsWith(t("stash.deleted.title"))), "the bin"),
  )
  await shows(t("stash.deleted.left", { count: 3 }))
  await press(t("stash.more.of", { name: "Corner Shop" }))
  await press(t("stash.purge.action"))
  await shows(t("stash.purge.text"))
  expect(sent.some((s) => s.method === "DELETE")).toBe(false)
  await press(t("stash.purge.action"))
  await shows(t("stash.deleted.empty"))
  expect(sent.filter((s) => s.method === "DELETE").map((s) => s.path)).toEqual(["/api/v1/stash-deleted/s1"])
})

test("an export needs a tick and names what stays behind", async () => {
  answers["GET /api/v1/stash"] = () => ({
    body: list([summary({}), summary({ id: "s2", name: "Half done", password: false })]),
  })
  answers["POST /api/v1/stash/export"] = () => ({ body: { csv: "name\n", exported: 1, passkeys: 0, failed: 0 } })
  start()
  await row("Corner Shop")
  await press(t("stash.more.label"))
  await press(t("stash.export.menu"))
  await shows(t("stash.export.leftText", { names: "Half done", count: 1 }))
  const go = (await button(t("stash.export.run", { count: 1 }))) as HTMLButtonElement
  expect(go.disabled).toBe(true)
  await click(await until(() => document.querySelector("[role=dialog] [role=checkbox]"), "the tick"))
  const saved: string[] = []
  const keep = (event: Event) => {
    if (!(event.target instanceof HTMLAnchorElement)) return
    event.preventDefault()
    saved.push(event.target.download)
  }
  const real = document.createElement.bind(document)
  document.createElement = (tag: string) => {
    const element = real(tag)
    if (tag === "a") element.addEventListener("click", keep)
    return element
  }
  await click(go)
  await shows(t("stash.export.ready"))
  document.createElement = real
  expect(saved).toEqual(["popcan-logins.csv"])
})

test("what a skill needs is one press away and offers the items that fit", async () => {
  const slot = {
    key: "shop",
    profile: 0,
    kind: "account",
    title: "Shop account",
    fields: [],
    apps: [],
    sites: [],
    skills: ["Find a train"],
    updatedAt: 0,
  }
  answers["GET /api/v1/stash-slots"] = () => ({ body: { slots: [slot] } })
  answers["GET /api/v1/stash"] = ({ kind }) => ({ body: list(!kind || kind === "login" ? [summary({})] : []) })
  start()
  await click(
    await until(() => all("button").find((b) => b.textContent?.includes(t("stash.slots.choose"))), "the notice"),
  )
  await shows("Shop account")
  expect(document.querySelector("[role=combobox]")?.getAttribute("aria-label")).toBe(
    t("stash.slots.itemFor", { title: "Shop account" }),
  )
})

test("a login that lost its place says so in the list, on its page, in its slot and among the deleted", async () => {
  const lost = summary({ unplaced: true })
  const slot = { key: "shop", profile: 0, kind: "account", title: "Shop account", updatedAt: 0 }
  const lists = { fields: [], apps: [], sites: [], skills: ["Find a train"] }
  const linked = { ...slot, ...lists, entry: { id: "s1", kind: "login", name: "Corner Shop" } }
  answers["GET /api/v1/stash"] = ({ kind }) => ({ body: list(!kind || kind === "login" ? [lost] : []) })
  answers["GET /api/v1/stash/s1"] = () => ({ body: entry({ unplaced: true, sites: [] }) })
  answers["GET /api/v1/stash-slots"] = () => ({ body: { slots: [linked, { ...slot, ...lists, key: "b" }] } })
  answers["GET /api/v1/stash-deleted"] = () => ({ body: { items: [{ ...lost, deletedAt: 100, goneAt: 200 }] } })
  await open()
  expect((await row("Corner Shop")).textContent).toContain(t("stash.unplaced.tag"))
  await shows(t("stash.unplaced.text"))
  await click(
    await until(() => all("button").find((b) => b.textContent?.includes(t("stash.slots.choose"))), "the notice"),
  )
  await until(
    () => document.querySelector("[role=dialog]")?.textContent?.includes(t("stash.unplaced.text")),
    "the slot",
  )
  await press(t("common.action.done"))
  await press(t("stash.unplaced.choose"))
  await shows(t("stash.unplaced.formText"))
  await press(t("common.action.cancel"))
  await click(
    await until(() => all("button").find((b) => b.textContent?.startsWith(t("stash.deleted.title"))), "the bin"),
  )
  await until(() => all("li").some((l) => l.textContent?.includes(t("stash.unplaced.text"))), "the deleted one")
})

test("taking the last app off a login for one profile warns before it is saved", async () => {
  answers["GET /api/v1/stash/s1"] = () => ({ body: entry({ apps: ["com.example.shop@10"] }) })
  await open()
  await press(t("common.action.edit"))
  const chip = await button("com.example.shop@10")
  expect(text()).not.toContain(t("stash.unplaced.formText"))
  await click(chip)
  await shows(t("stash.unplaced.formText"))
  await click(chip)
  expect(text()).not.toContain(t("stash.unplaced.formText"))
})

test("deleting everything asks first and says so afterwards", async () => {
  let items = [summary({ passkeys: 2 })]
  answers["GET /api/v1/stash"] = () => ({ body: list(items) })
  answers["DELETE /api/v1/stash"] = () => {
    items = []
    return { body: { deleted: 1 } }
  }
  start()
  await row("Corner Shop")
  await press(t("stash.more.label"))
  await press(t("stash.clear.menu"))
  await shows(t("stash.clear.passkeys", { count: 2 }))
  await press(t("stash.clear.action"))
  await shows(t("stash.first.title"))
  await shows(t("stash.said.cleared"))
})

test("an address that names an app narrows the list until the owner takes it off", async () => {
  history.replaceState(null, "", "/stash?app=com.example.shop")
  const real = globalThis.fetch
  const asked: string[] = []
  globalThis.fetch = ((input: RequestInfo | URL, init?: RequestInit) => {
    asked.push(input instanceof Request ? input.url : input.toString())
    return real(input, init)
  }) as typeof fetch
  start()
  const off = t("stash.filter.remove", { filter: t("stash.filter.app", { app: "com.example.shop" }) })
  await button(off)
  expect(asked.some((a) => a.includes("app=com.example.shop"))).toBe(true)
  await press(off)
  await until(() => location.search === "", "the plain address")
})

test("a file that cannot be read adds nothing, a good one says what to do next", async () => {
  let good = false
  answers["POST /api/v1/stash/import"] = () =>
    good ? { body: { imported: 3, skipped: 1 } } : { status: 422, body: { detail: "unreadable" } }
  start()
  await row("Corner Shop")
  await press(t("stash.more.label"))
  await press(t("stash.import.title"))
  const choose = async (name: string) => {
    const field = await until(() => document.querySelector<HTMLInputElement>("input[type=file]"), "the file field")
    Object.defineProperty(field, "files", { value: [new File([name], name, { type: "text/csv" })] })
    field.dispatchEvent(new Event("change", { bubbles: true }))
    await shows(name)
  }
  await choose("bad.csv")
  await press(t("stash.import.run"))
  await shows(t("stash.import.refused"))
  await press(t("stash.import.another"))
  good = true
  await choose("logins.csv")
  await press(t("stash.import.run"))
  await shows(t("stash.import.added", { count: 3 }))
  expect(text()).toContain(t("stash.import.deleteFile", { file: "logins.csv" }))
  expect(text()).toContain(t("stash.import.skipped", { count: 1 }))
})

test("the last passkey is named as the only way in before it goes, and a joined login can be taken out", async () => {
  let now = entry({
    password: false,
    passkeys: 1,
    keys: [{ id: "pk1", site: "shop.example", createdAt: 100 }],
    parts: [{ id: "p1", name: "Old shop", access: "ask", joinedAt: 0, stricter: true }],
  })
  answers["GET /api/v1/stash/s1"] = () => ({ body: now })
  answers["DELETE /api/v1/stash/s1/passkeys/pk1"] = () => {
    now = { ...now, version: 2, passkeys: 0, keys: [] }
    return { body: now }
  }
  answers["POST /api/v1/stash/s1/take-out"] = () => {
    now = { ...now, version: 3, parts: [] }
    return { body: now }
  }
  await open()
  await shows(t("stash.access.sinceAsk", { name: "Old shop" }))
  const remove = await until(
    () => all("button").find((b) => b.textContent === t("common.action.remove")),
    "the button of the passkey",
  )
  await click(remove)
  await shows(t("stash.passkey.only"))
  await click(
    await until(
      () => all("[role=dialog] button").find((b) => b.textContent === t("common.action.remove")),
      "the answer",
    ),
  )
  await shows(t("stash.password.unfinished"))
  await press(t("stash.parts.takeOutName", { name: "Old shop" }))
  await shows(t("stash.parts.text", { name: "Corner Shop" }))
  await press(t("stash.parts.takeOut"))
  await shows(t("stash.said.apart", { name: "Old shop" }))
  expect(made("POST", "/api/v1/stash/s1/take-out")[0]?.body).toEqual({ part: "p1" })
})
