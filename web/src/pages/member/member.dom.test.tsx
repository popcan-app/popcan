import { afterEach, expect, mock, test } from "bun:test"
import { StrictMode } from "react"
import { button, byText, click, goTo, heading, mount, type, until, type Mounted } from "../../testing/dom"
import { Refusal, serve, type Route } from "../../testing/server"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { App } = await import("../../app")
const { Open } = await import("./open")

const ME = { person: "p1", name: "Mara", email: "", host: "Alex", expires: 2_000_000_000 }
const FILMS = { id: "films", title: "Films", icon: "", address: "https://films.example.net", works: true, login: true }
const NOTES = { id: "notes", title: "Notes", icon: "", address: "", works: false, login: false }
const begun = () => ({
  ceremony: "c",
  options: { publicKey: { challenge: "AA", user: { id: "AA", name: "Mara", displayName: "Mara" } } },
})

let app: Mounted | undefined
let server: ReturnType<typeof serve> | undefined

function open(path: string, routes: Record<string, Route>) {
  goTo(path)
  server = serve(routes)
  app = mount(<App />)
  return server
}

afterEach(() => {
  app?.unmount()
  app = undefined
  server?.stop()
  Reflect.deleteProperty(window, "PublicKeyCredential")
  Reflect.deleteProperty(navigator, "credentials")
  goTo("/")
})

const bytes = () => new ArrayBuffer(1)

function passkeys(ask: () => Promise<unknown> = () => Promise.resolve()) {
  const key = {
    id: "k",
    rawId: bytes(),
    type: "public-key",
    response: {
      clientDataJSON: bytes(),
      attestationObject: bytes(),
      getTransports: () => [],
      authenticatorData: bytes(),
      signature: bytes(),
      userHandle: null,
    },
  }
  const give = () => ask().then(() => key)
  Object.defineProperty(window, "isSecureContext", { configurable: true, value: true })
  Object.defineProperty(window, "PublicKeyCredential", { configurable: true, value: () => undefined })
  Object.defineProperty(navigator, "credentials", { configurable: true, value: { get: give, create: give } })
}

const onlyTheirs = () =>
  expect(server?.asked.map((a) => a.path).filter((p) => !p.startsWith("/me") && !p.startsWith("/door/"))).toEqual([])

test("an invitation is accepted with a passkey, and the browser asks nothing about the panel", async () => {
  passkeys()
  let inside = false
  open("/invite#pci_token", {
    "POST /me/invitation/check": () => ({ name: "Mara", host: "Alex", apps: ["Films", "Notes"], again: false }),
    "POST /me/invitation/begin": begun,
    "POST /me/invitation/finish": () => {
      inside = true
      return { ok: true }
    },
    "GET /me": () => (inside ? ME : new Refusal(401)),
    "GET /me/apps": () => [FILMS, NOTES],
  })
  await heading("Alex invites you, Mara")
  expect(document.body.textContent).toContain("Films and Notes")
  await click(await button("Make a passkey"))
  await heading("You are in, Mara")
  expect(window.location.hash).toBe("")
  await click(await button("Go to Home"))
  await until(() => byText("h2", "Hello, Mara"), "Home")
  expect(window.location.pathname).toBe("/my-apps")
  expect(server?.sent("POST", "/me/invitation/check")).toEqual([{ token: "pci_token" }])
  onlyTheirs()
})

test("a link that was stopped works on, and one that was used, is old or unknown says so", async () => {
  passkeys(() => Promise.reject(new DOMException("", "NotAllowedError")))
  let link: unknown = { name: "Mara", host: "Alex", apps: [], again: true }
  open("/invite#a", { "POST /me/invitation/check": () => link, "POST /me/invitation/begin": begun })
  await heading("Make a new passkey, Mara")
  await click(await button("Make a passkey"))
  await until(() => byText("[role=status]", /your link still works/), "the calm line")
  for (const [code, title] of [
    ["link-used", "This link was already used"],
    ["link-expired", "This link is too old"],
    [undefined, "This link no longer works"],
  ] as const) {
    app?.unmount()
    link = new Refusal(400, code ? { code } : {})
    goTo(`/invite#${title.length}`)
    app = mount(<App />)
    await heading(title)
  }
})

test("Home shows only what is theirs, and a sign-in of an app on request", async () => {
  open("/my-apps", {
    "GET /me": () => ME,
    "GET /me/apps": () => [FILMS, NOTES],
    "POST /me/apps/films/login": () => ({ login: "mara", password: "hers alone" }),
  })
  await until(() => byText("h2", "Hello, Mara"), "Home")
  const link = document.querySelector<HTMLAnchorElement>("main a[href='/open/films']")
  expect([link?.target, link?.rel]).toEqual(["_blank", "noopener"])
  expect(document.body.textContent).toContain("Has no address yet. Only Alex can change that")
  expect(document.body.textContent).not.toContain("mara")
  await click(await button("Show your sign-in"))
  await until(() => byText("[role=dialog]", /Your sign-in for Films/), "the sign-in")
  expect(document.querySelector("[role=dialog]")?.textContent).toContain("mara")
  expect(document.querySelector("[role=dialog]")?.textContent).not.toContain("hers alone")
  onlyTheirs()
})

test("somebody who is signed out signs in as a member, and signs out again", async () => {
  passkeys()
  let inside = false
  open("/my-apps/account", {
    "GET /me": () => (inside ? ME : new Refusal(401)),
    "GET /me/apps": () => [],
    "GET /me/passkeys": () => [{ id: "k", name: "Phone", created: 1, lastUsed: 0 }],
    "GET /me/sessions": () => [{ userAgent: "Firefox/1", created: 1, lastUsed: 1, here: true }],
    "POST /me/sign-in/begin": begun,
    "POST /me/sign-in/finish": () => {
      inside = true
      return { ok: true }
    },
    "DELETE /me": () => {
      inside = false
      return { ok: true }
    },
  })
  await heading("Welcome back")
  await click(await button("Sign in with a passkey"))
  await until(() => byText("h2", "Mara"), "the account")
  await until(() => byText("bdi", "Phone"), "the passkey")
  expect(byText("button", "Remove")).toBeUndefined()
  await click(await button("Sign out here"))
  await heading("You are signed out")
  onlyTheirs()
})

const account = (over: Record<string, Route>): Record<string, Route> => ({
  "GET /me": () => ME,
  "GET /me/apps": () => [],
  "GET /me/passkeys": () => [{ id: "k", name: "Phone", created: 1, lastUsed: 0 }],
  "GET /me/sessions": () => [],
  ...over,
})

test("an old sign-in is confirmed before a passkey is added", async () => {
  passkeys()
  let fresh = false
  open(
    "/my-apps/account",
    account({
      "POST /me/passkeys/begin": () => (fresh ? begun() : new Refusal(428)),
      "POST /me/passkeys/finish": () => undefined,
      "POST /me/sign-in/begin": begun,
      "POST /me/sign-in/finish": () => {
        fresh = true
        return { ok: true }
      },
    }),
  )
  await click(await button("Add a passkey"))
  await type("[name=passkey-name]", "Tablet")
  await click(await button("Go on"))
  await click(await button("Use a passkey"))
  await until(() => byText("[role=status]", /Now make the passkey/), "confirmed")
  await click(await button("Go on"))
  await until(() => !document.querySelector("[role=dialog]"), "the dialog closes")
  expect(server?.sent("POST", "/me/passkeys/begin")).toEqual([{ name: "Tablet" }, { name: "Tablet" }])
  expect(server?.sent("POST", "/me/passkeys/finish")).toHaveLength(1)
})

test("somebody else's passkey at the confirmation shows their page and adds nothing", async () => {
  passkeys()
  let who = ME
  open(
    "/my-apps/account",
    account({
      "GET /me": () => who,
      "POST /me/passkeys/begin": () => new Refusal(428),
      "POST /me/sign-in/begin": begun,
      "POST /me/sign-in/finish": () => {
        who = { ...ME, person: "p2", name: "Theo" }
        return { ok: true }
      },
    }),
  )
  await click(await button("Add a passkey"))
  await click(await button("Go on"))
  await click(await button("Use a passkey"))
  await until(() => byText("h2", "Theo"), "Theo's account")
  expect(document.querySelector("[role=dialog]")).toBeNull()
})

test("the owner's browser and a part that is off say so", async () => {
  let answer = new Refusal(403, { code: "owner" })
  open("/my-apps", { "GET /me": () => answer })
  await heading("You are the owner here")
  app?.unmount()
  answer = new Refusal(409, { code: "off" })
  app = mount(<App />)
  await heading("Nothing is shared here now")
})

const cameFrom = (page: string) => Object.defineProperty(document, "referrer", { configurable: true, value: page })

function openedBy(from: string, routes: Record<string, Route>, said?: "self" | "once") {
  goTo("/open/films")
  cameFrom(from)
  server = serve(routes)
  const sent: unknown[] = []
  app = mount(
    <Open
      app="films"
      nonce=""
      said={said}
      send={(o) => {
        sent.push(o)
        return () => undefined
      }}
    />,
  )
  return sent
}

const FORM = { action: "https://films.example.net/.popcan/enter", ticket: "once", frame: true }

test("an app opened from the panel is signed in, and a link from elsewhere waits for a click", async () => {
  const routes = { "POST /door/films/open": () => FORM }
  let sent = openedBy("http://localhost/my-apps", routes)
  await until(() => sent.length > 0, "the form")
  expect(sent).toEqual([FORM])
  app?.unmount()
  server?.stop()
  sent = openedBy("https://evil.example/", routes)
  await heading("Open the app again")
  expect(server?.asked).toEqual([])
  await click(await button("Open"))
  await until(() => sent.length > 0, "the form")
  Reflect.deleteProperty(document, "referrer")
})

test("who signs in alone in an app is let in without a sign-in", async () => {
  const sent = openedBy("http://localhost/apps/server/app/films/open", { "POST /door/films/open": () => FORM }, "self")
  await until(() => sent.length > 0, "the form")
  expect(server?.asked.map((a) => a.path + a.query)).toEqual(["/door/films/open?self=true"])
  Reflect.deleteProperty(document, "referrer")
})

test("only a page of the panel can bring the yes of the owner along", async () => {
  const routes = { "POST /door/films/open": () => FORM }
  let sent = openedBy("http://localhost/apps/server/app/films/open", routes, "once")
  await until(() => sent.length > 0, "the form")
  expect(server?.asked.map((a) => a.query)).toEqual(["?once=true"])
  app?.unmount()
  server?.stop()
  sent = openedBy("https://evil.example/", routes, "once")
  await click(await button("Open"))
  await until(() => sent.length > 0, "the form")
  expect(server?.asked.map((a) => a.query)).toEqual([""])
  Reflect.deleteProperty(document, "referrer")
})

test("a form that leads to no web address is not sent", async () => {
  const sent = openedBy("http://localhost/my-apps", {
    "POST /door/films/open": () => ({ ...FORM, action: "javascript:alert(1)" }),
  })
  await heading("This page has no answer")
  expect(sent).toEqual([])
  Reflect.deleteProperty(document, "referrer")
})

let doors = 0
const newHash = () => String(++doors).padStart(43, "h")

function door(routes: Record<string, Route>, nonce = newHash()) {
  goTo(`/open/films?n=${nonce}`)
  server = serve(routes)
  const left: string[] = []
  const leave = (url: string) => left.push(url)
  app = mount(
    <StrictMode>
      <Open app="films" nonce={nonce} leave={leave} />
    </StrictMode>,
  )
  return left
}

const TICKET = "https://films.example.net/.popcan/in?c=code"

test("an app is opened where the server says, once, and its hash leaves the address", async () => {
  const nonce = newHash()
  const left = door({ "POST /door/films/enter": () => ({ url: TICKET }) }, nonce)
  await until(() => left.length > 0, "the way in")
  expect(left).toEqual([TICKET])
  expect(window.location.href).toBe("http://localhost/open/films")
  expect(server?.sent("POST", "/door/films/enter")).toEqual([{ nonce }])
})

test("an answer that is no web address leads nowhere", async () => {
  const left = door({ "POST /door/films/enter": () => ({ url: "javascript:alert(1)" }) })
  await heading("This page has no answer")
  expect(left).toEqual([])
})

test("a member signs in and goes on to the app", async () => {
  passkeys()
  let inside = false
  const left = door({
    "POST /door/films/enter": () => (inside ? { url: TICKET } : new Refusal(401)),
    "POST /me/sign-in/begin": begun,
    "POST /me/sign-in/finish": () => {
      inside = true
      return { ok: true }
    },
  })
  await heading("Sign in to go on")
  await click(await button("I was invited"))
  await click(await button("Sign in with a passkey"))
  await until(() => left.length > 0, "the way in")
  expect(left).toEqual([TICKET])
  onlyTheirs()
})

test("the owner signs in and goes on to the app", async () => {
  let inside = false
  const left = door({
    "POST /door/films/enter": () => (inside ? { url: TICKET } : new Refusal(401)),
    "GET /session": () => ({ hasOwner: true, hasPassword: true, passkeys: 0, signedIn: false }),
    "POST /session/password": () => {
      inside = true
      return {}
    },
  })
  await click(await button("This is my Popcan"))
  await type("[name=password]", "the right one")
  await click(await button("Sign in"))
  await until(() => left.length > 0, "the way in")
})

test("what cannot be opened says why, and nothing is asked without a hash", async () => {
  for (const [answer, title] of [
    [new Refusal(403, { code: "closed" }), "You cannot open this app"],
    [new Refusal(404), "This app is not here"],
    [new Refusal(409, { code: "address" }), "This app cannot be opened yet"],
    [new Refusal(409, { code: "off" }), "Nothing is shared here now"],
  ] as const) {
    const left = door({ "POST /door/films/enter": () => answer })
    await heading(title)
    expect(left).toEqual([])
    app?.unmount()
    server?.stop()
  }
  door({}, "")
  await heading("Open the app again")
  expect(server?.asked).toEqual([])
})

test("the owner's sign-in offers the way of the invited only when there is one", async () => {
  const session = { hasOwner: true, hasPassword: true, passkeys: 0, signedIn: false }
  let members = false
  open("/", { "GET /session": () => ({ ...session, members }), "GET /me": () => new Refusal(401) })
  await heading("Welcome back")
  expect(byText("button", "I was invited here")).toBeUndefined()
  app?.unmount()
  members = true
  app = mount(<App />)
  await click(await button("I was invited here"))
  await until(() => document.body.textContent?.includes("Sign in to see what is shared with you."), "their sign-in")
  expect(window.location.pathname).toBe("/my-apps")
})

test("a member connects a device of their own after one more look at the passkey", async () => {
  passkeys()
  let fresh = false
  const made: unknown[] = []
  open("/my-apps", {
    "GET /me": () => ME,
    "GET /me/apps": () => [FILMS, NOTES],
    "GET /me/apps/films/keys": () => ({
      keys: made,
      address: FILMS.address,
      header: "X-Popcan-Key",
      phones: "",
    }),
    "POST /me/apps/films/keys": () => {
      if (!fresh) return new Refusal(428)
      const key = { id: "key_1", name: "Phone", person: "", created: 1, used: 0 }
      made.push(key)
      return { key, value: "pcd_x" }
    },
    "POST /me/sign-in/begin": begun,
    "POST /me/sign-in/finish": () => {
      fresh = true
      return { ok: true }
    },
  })
  await click(await button("Connect a phone app"))
  await click(await button("Connect a device"))
  await type("[name=device-name]", "Phone")
  await click(await button("Make a key"))
  await click(await button("Use a passkey"))
  await until(() => byText("[role=dialog] h2", "Enter this on “Phone”"), "the key")
  expect(document.body.textContent).toContain("X-Popcan-Key")
  await click(await button("Done"))
  await until(() => byText("bdi", "Phone"), "it is in the list")
  expect(server?.sent("POST", "/me/apps/films/keys")).toEqual([{ name: "Phone" }, { name: "Phone" }])
  onlyTheirs()
})

test("an app of several pages lists them, and one that is down is no link", async () => {
  const pages = [
    { service: "shows", title: "Series", program: "Shows", path: "/open/films?page=shows", up: true },
    { service: "seed", title: "Torrents", path: "/open/films?page=seed", up: false },
  ]
  open("/my-apps", { "GET /me": () => ME, "GET /me/apps": () => [{ ...FILMS, pages }] })
  const list = await until(() => document.querySelector("ul[aria-label='Pages of Films']"), "the pages")
  expect([...list.querySelectorAll("a")].map((a) => a.getAttribute("href"))).toEqual(["/open/films?page=shows"])
  expect(list.textContent).toContain("Does not answer now")
  expect(document.querySelector("main a[href='/open/films']")).toBeNull()
})

test("an unknown page leads the owner to the app, and others to the way back", async () => {
  for (const signedIn of [true, false]) {
    goTo("/open/films?page=old")
    cameFrom("http://localhost/apps")
    server = serve({
      "POST /door/films/open": () => new Refusal(404),
      "GET /session": () => ({ signedIn }),
    })
    app = mount(<Open app="films" nonce="" page="old" />)
    if (signedIn) await until(() => window.location.pathname === "/apps/server/app/films", "the app")
    else await until(() => byText("button", "Go to your apps"), "the way back")
    app.unmount()
    server.stop()
  }
})

test("the way into a further page asks for that page", async () => {
  const asked: string[] = []
  const real = globalThis.fetch
  const answers = {
    "POST /door/films/enter": () => ({ url: "https://shows.example.org/in" }),
    "POST /door/films/open": () => ({ action: "https://shows.example.org/in", frame: false, ticket: "x" }),
  }
  for (const nonce of ["a".repeat(43), ""]) {
    goTo(`/open/films?page=shows${nonce && `&n=${nonce}`}`)
    cameFrom("http://localhost/apps")
    server = serve(answers)
    const inner = globalThis.fetch
    globalThis.fetch = ((at: string, init?: RequestInit) => {
      asked.push(at)
      return inner(at, init)
    }) as typeof fetch
    const gone: string[] = []
    app = mount(
      <Open
        app="films"
        nonce={nonce}
        page="shows"
        leave={(url) => gone.push(url)}
        send={(o) => {
          gone.push(o.action)
          return () => undefined
        }}
      />,
    )
    await until(() => gone.length > 0, "the page")
    app.unmount()
    server.stop()
  }
  globalThis.fetch = real
  expect(asked.filter((x) => x.includes("/door/"))).toEqual([
    "/api/v1/door/films/enter?page=shows",
    "/api/v1/door/films/open?page=shows",
  ])
})
