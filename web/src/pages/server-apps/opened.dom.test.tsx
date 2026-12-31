import { afterEach, expect, mock, spyOn, test } from "bun:test"
import { serverAppsRemove, type DoorOpening, type ServerAppDetail, type ServerAppSignIn } from "../../api/api.gen"
import { button, click, type Mounted, type, until } from "../../testing/dom"
import { named, openPage, restore, serve, setNarrow } from "../../testing/page"
import { detail, opening, serverApp, signIn } from "../../testing/server-apps"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { Opened } = await import("./opened")
const { default: Apps } = await import("../apps")
const { PageSlotsContext } = await import("../../shell/slots")

let page: Mounted | undefined
afterEach(async () => {
  page?.unmount()
  page = undefined
  serve({ "DELETE /server-apps/none": {} })
  await serverAppsRemove({ app: "none" })
  restore()
})

const says = (text: string) => until(() => document.body.textContent?.includes(text), text)
const has = (text: string) => document.body.textContent?.includes(text) ?? false
const frame = () => until(() => document.querySelector("iframe"), "the frame")
const ask = "Sign you in to Notes?"

interface Asked {
  app?: Partial<ServerAppDetail>
  /** What the server says of the sign-in, one after the other; the last one stays */
  signs?: (Partial<ServerAppSignIn> | Response)[]
  door?: DoorOpening | (() => unknown)
  more?: Parameters<typeof serve>[0]
}

async function opened({ app = {}, signs = [{}], door = opening(), more = {} }: Asked = {}) {
  let n = 0
  const forms: unknown[] = []
  const folds: boolean[] = []
  const sent = serve({
    "/server-apps/notes/signin": () => {
      const now = signs[Math.min(n++, signs.length - 1)] ?? {}
      return now instanceof Response ? now.clone() : signIn(now)
    },
    "PUT /server-apps/notes/signin": signIn({ always: true }),
    "POST /server-apps/notes/card/seen": detail(),
    "POST /server-apps/notes/secrets/ADMIN_PASSWORD/show": { value: "correct horse" },
    "POST /door/notes/open": door,
    ...more,
  })
  const send = (o: DoorOpening, target?: string) => {
    forms.push([o, target])
    return () => undefined
  }
  const slots = {
    header: document.body,
    inspector: null,
    inbox: null,
    setInspector: () => undefined,
    setFolded: (on: boolean) => void folds.push(on),
  }
  const Page = () => (
    <PageSlotsContext value={slots}>
      <Opened detail={detail(app)} send={send} />
    </PageSlotsContext>
  )
  page = await openPage("/apps/server/app/notes/open", Page)
  return { sent, forms, folds }
}

const door = (sent: { path: string; body: unknown }[]) => sent.filter((s) => s.path === "/door/notes/open")

async function load() {
  const f = await frame()
  await new Promise((done) => setTimeout(done, 5))
  f.dispatchEvent(new Event("load"))
}

test("the first opening asks, and yes signs in now and every time", async () => {
  const { sent, forms } = await opened({ signs: [{}, { always: true, last: "done", at: 5 }] })
  await says(ask)
  await says("Notes never sees your Popcan password.")
  expect(door(sent)).toEqual([])
  expect(document.querySelector("iframe")).toBeNull()
  await click(await button("Sign me in"))
  await until(() => forms.length === 1, "the form")
  expect(sent.map((s) => [s.method, s.path, s.body])).toEqual([
    ["PUT", "/server-apps/notes/signin", { always: true }],
    ["POST", "/door/notes/open", undefined],
  ])
  await says("Signing you in to Notes")
  await load()
  await says("Signed in as owner")
  expect((await frame()).className).not.toContain("invisible")
})

test("yes without the tick is for this time only", async () => {
  const { sent } = await opened()
  await says(ask)
  await click(await until(() => document.querySelector('[role="checkbox"]'), "the tick"))
  await click(await button("Sign me in"))
  await frame()
  expect(sent.some((s) => s.method === "PUT")).toBe(false)
  expect(door(sent)).toHaveLength(1)
})

test("no opens the app without a sign-in, and changes nothing for the next time", async () => {
  const { sent } = await opened()
  await click(await button("I do it myself"))
  await load()
  expect(sent.map((s) => s.path)).toEqual(["/door/notes/open"])
  await until(() => !has("Opening Notes"), "the page")
  expect(has("Signed in as")).toBe(false)
})

test("an app without an account says that Popcan makes one", async () => {
  await opened({ signs: [{ makes: true }] })
  await says("Notes has no account yet")
})

test("an app that signs in every time does not ask", async () => {
  const { sent } = await opened({ signs: [{ always: true, at: 5 }] })
  await frame()
  expect(has(ask)).toBe(false)
  expect(door(sent)).toHaveLength(1)
})

test("the frame of an app cannot lead the panel away", async () => {
  const { forms } = await opened({ signs: [{ always: true }] })
  const f = await frame()
  await until(() => forms.length > 0, "the form")
  expect(forms).toEqual([[opening(), f.name]])
  expect(f.title).toBe("Notes")
  expect(f.getAttribute("sandbox")).not.toContain("top-navigation")
  expect(f.getAttribute("allow")).toContain("camera https://notes.example.net;")
})

for (const narrow of [false, true])
  test(`a password the app does not take is shown beside it, narrow: ${narrow}`, async () => {
    setNarrow(narrow)
    const { sent } = await opened({
      signs: [
        { always: true, at: 5 },
        { always: true, last: "refused", at: 9 },
      ],
    })
    await load()
    const side = await until(() => document.querySelector("aside"), "the side")
    expect(side.querySelector('[role="alert"]')?.textContent).toContain("Popcan could not sign you in")
    expect(side.textContent).toContain("owner")
    expect(side.textContent).not.toContain("correct horse")
    await says("Not signed in")
    expect(document.querySelector("iframe")).not.toBeNull()
    await click(await button("Show"))
    await says("correct horse")
    await click(await button("Try again"))
    await until(() => door(sent).length === 2, "another try")
  })

test("a sign-in that did not work is told when the password did", async () => {
  await opened({
    signs: [
      { always: true, at: 5 },
      { always: true, last: "password", at: 9 },
    ],
  })
  await load()
  await says("Signed in with your password. Popcan's sign-in did not work.")
})

test("another password is saved and tried", async () => {
  const { sent } = await opened({
    signs: [
      { always: true, at: 5 },
      { always: true, last: "refused", at: 9 },
    ],
  })
  await load()
  await click(await button("Save another password"))
  await type('aside input[type="password"]', "battery staple")
  await click(await button("Save"))
  await until(() => door(sent).length === 2, "another try")
  expect(sent.find((s) => s.method === "PUT")?.body).toEqual({ login: "owner", password: "battery staple" })
})

test("an app that does not answer can be tried again", async () => {
  const { sent } = await opened({
    signs: [
      { always: true, at: 5 },
      { always: true, last: "silent", at: 9 },
    ],
  })
  await load()
  await says("Notes does not answer")
  expect(document.querySelector("iframe")).toBeNull()
  await click(await button("Try again"))
  await until(() => door(sent).length === 2, "another try")
})

test("an opening that is refused, or leads to no web address, says so", async () => {
  await opened({ signs: [{ always: true }], door: () => new Response("{}", { status: 503 }) })
  await says("Notes could not be opened")
  page?.unmount()
  const { forms } = await opened({ signs: [{ always: true }], door: opening({ action: "javascript:alert(1)" }) })
  await says("Notes could not be opened")
  expect(forms).toEqual([])
})

test("an app that works in no frame opens in a tab, with the answer of the owner", async () => {
  const { forms } = await opened({ door: opening({ frame: false }) })
  await click(await button("I do it myself"))
  await says("Notes opens in a new tab")
  const link = await until(() => document.querySelector<HTMLElement>('a[target="_blank"]'), "the link")
  expect(link.getAttribute("href")).toBe("/open/notes?self=1")
  expect(link.textContent).toContain("opens a new tab")
  expect(document.querySelector("iframe")).toBeNull()
  expect(forms).toEqual([])
  page?.unmount()
  await opened({ signs: [{ always: true }], door: opening({ frame: false }) })
  await says("Popcan signs you in there.")
  expect(document.querySelector('a[target="_blank"]')?.getAttribute("href")).toBe("/open/notes")
  page?.unmount()
  await opened({ door: opening({ frame: false }) })
  await click(await button("Sign me in"))
  await until(() => document.querySelector('a[target="_blank"][href="/open/notes?once=1"]'), "the link")
})

test("a new tab keeps to what the owner said", async () => {
  const open = spyOn(window, "open").mockReturnValue(null)
  await opened()
  await click(await button("I do it myself"))
  await load()
  await click(await button("Open in a new tab"))
  expect(open.mock.calls.map(([url]) => url)).toEqual(["/open/notes?self=1"])
  open.mockRestore()
})

test("a server that cannot sign in opens the app as it is", async () => {
  await opened({ signs: [new Response(JSON.stringify({ code: "not-built" }), { status: 501 })] })
  await load()
  await until(() => !has("Opening Notes"), "the page")
  expect(has(ask)).toBe(false)
})

const PASSWORD = { kind: "password" as const, login: "owner", secret: "ADMIN_PASSWORD", seen: 0 }

for (const [card, text] of [
  [PASSWORD, "correct horse"],
  [{ ...PASSWORD, refused: true }, "Try them yourself"],
  [{ kind: "signup" as const, seen: 0 }, "The first person to sign up owns this app. Do it now."],
  [{ kind: "file" as const, says: "Sign in as me@example.com.", seen: 0 }, "Sign in as me@example.com."],
] as const)
  test(`where Popcan cannot sign in, the first opening says how: ${text}`, async () => {
    const { sent } = await opened({ app: { first: true, card }, signs: [{ known: false }] })
    await says("Your first sign-in to Notes")
    await says(text)
    expect(document.querySelector("iframe")).toBeNull()
    await click(await button("Open"))
    await frame()
    expect(sent.some((s) => s.path.endsWith("/card/seen"))).toBe(true)
  })

test("an app that does not run is not opened", async () => {
  const { sent } = await opened({ app: { state: "stopped" } })
  await says("Notes is not running")
  await click(await button("About Notes"))
  expect(location.pathname).toBe("/apps/server/app/notes")
  expect(sent).toEqual([])
})

test("the sidebar is hidden while the owner wants it, and is back afterwards", async () => {
  const { folds } = await opened({ signs: [{ always: true }] })
  await click(await until(() => named("Hide the sidebar", "button"), "the button"))
  await until(() => named("Show the sidebar", "button"), "the other button")
  expect(folds.at(-1)).toBe(true)
  page?.unmount()
  page = undefined
  await until(() => folds.at(-1) === false, "the sidebar")
})

test("name and password are in the menu of an open app", async () => {
  await opened({ signs: [{ always: true, at: 5 }] })
  await load()
  await click(await until(() => document.querySelector('header button[aria-haspopup="menu"]'), "the menu"))
  await click(await until(() => named("Show login and password", '[role="menuitem"]'), "the item"))
  const side = await until(() => document.querySelector("aside"), "the side")
  expect(side.textContent).toContain("Login and password")
  expect(side.querySelector('[role="alert"]')).toBeNull()
  await click(await until(() => named("Close", "aside button"), "Close"))
  await until(() => document.querySelector("aside") === null, "no side")
})

test("the page of an app turns the sign-in without a question on and off", async () => {
  const settings = [{ key: "serverapps.enabled", value: "true", kind: "string", group: "x", isSet: true }]
  const sent = serve({
    "/settings": settings,
    "/server-apps/notes": detail({ card: { ...PASSWORD, refused: true, seen: 1 } }),
    "/server-apps/notes/signin": signIn({ always: true }),
    "PUT /server-apps/notes/signin": signIn(),
  })
  page = await openPage("/apps/server/app/notes", Apps)
  await says("own try of this sign-in did not work")
  const flip = await until(() => named("Sign me in every time without asking", '[role="switch"]'), "the switch")
  expect(flip.getAttribute("aria-checked")).toBe("true")
  await click(flip)
  await until(() => sent.length === 1, "the change")
  expect(sent[0]?.body).toEqual({ always: false })
})

test("the first app at home says that its address has to stay", async () => {
  const settings = [{ key: "serverapps.enabled", value: "true", kind: "string", group: "x", isSet: true }]
  const first = { first: true, card: PASSWORD }
  const home = { address: "http://192.168.1.20:8101" }
  for (const [answers, others, advised] of [
    [home, [], true],
    [home, [serverApp({ id: "wiki" })], false],
    [{}, [], false],
  ] as const) {
    serve({
      "/settings": settings,
      "/server-apps/notes": detail({ ...first, ...answers }),
      "/server-apps": [serverApp({ ...first, ...answers }), ...others],
    })
    page = await openPage("/apps/server/app/notes", Apps)
    await says("Look after it")
    for (let i = 0; i < 5; i++) await new Promise((done) => setTimeout(done))
    expect(has("Give this server an address that stays")).toBe(advised)
    page.unmount()
    page = undefined
  }
})
