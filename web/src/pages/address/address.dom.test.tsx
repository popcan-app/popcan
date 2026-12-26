import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import type { AddressAddressNow, AddressAppsNow, TunnelOverview } from "../../api/api.gen"
import { click, mount, settle, until, type Mounted } from "../../testing/dom"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { ROUTES } = await import("../../routes")
const { match, navigate, useLocation } = await import("../../lib/router")
const { StatusProvider } = await import("../../shell/status")
const { t } = await import("../../i18n")
const { kitProps } = await import("../../i18n/kit.gen")
const { default: Settings } = await import("../settings")

function Here() {
  const location = useLocation()
  const found = ROUTES.filter((r) => r.section === "settings")
    .map((r) => match(r.path, location))
    .find((m) => m !== null)
  return <StatusProvider>{found ? <Settings match={found} /> : null}</StatusProvider>
}

const realFetch = globalThis.fetch
const realMedia = window.matchMedia
let app: Mounted | undefined
let settings: Record<string, string>
let address: AddressAddressNow
let tunnel: TunnelOverview
let tokens: unknown[]
let asked: { path: string; method: string; body: unknown }[]
let answers: Record<string, () => Response>

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } })
const refuse = (code: string, location?: string) =>
  json({ detail: "no", code, errors: location ? [{ location }] : undefined }, 409)

beforeEach(() => {
  settings = {}
  address = { listens: "network", own: "http://192.168.1.20:8080", port: 8080, panel: {}, pages: {} }
  tunnel = { state: "off", tokenUrl: "https://dash.cloudflare.com/token" }
  tokens = []
  asked = []
  answers = {}
  globalThis.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(input instanceof Request ? input.url : String(input), "http://localhost")
    const path = url.pathname.replace("/api/v1/", "")
    const method = init?.method ?? "GET"
    const body: unknown = typeof init?.body === "string" ? JSON.parse(init.body) : undefined
    if (method !== "GET") asked.push({ path, method, body })
    const own = answers[`${method} ${path}`]
    if (own) return own()
    if (path === "settings")
      return json(
        Object.entries(settings).map(([key, value]) => ({ key, value, kind: "string", group: "x", isSet: true })),
      )
    if (path.startsWith("settings/")) {
      settings[path.slice("settings/".length)] = (body as { value: string }).value
      return json({})
    }
    if (path === "address") return json(address)
    if (path === "tunnel") return json(tunnel)
    if (path === "tokens") return json(tokens)
    return json({ detail: "not here" }, 404)
  }) as typeof fetch
})

afterEach(() => {
  app?.unmount()
  app = undefined
  globalThis.fetch = realFetch
  window.matchMedia = realMedia
})

async function open(path: string, narrow = false) {
  window.matchMedia = ((query: string) => ({
    matches: narrow && query.includes("47.99rem"),
    media: query,
    addEventListener: () => {},
    removeEventListener: () => {},
  })) as unknown as typeof window.matchMedia
  history.replaceState(null, "", path)
  app = mount(<Here />)
  await until(() => document.querySelector("[data-slot=settings-map]"), "the settings")
}

const names = (over: Partial<AddressAppsNow>) => {
  settings["serverapps.enabled"] = "true"
  answers["GET address/apps"] = () => json({ way: "none", problems: [], apps: [], ...over })
}

const page = () => document.querySelector<HTMLElement>("[data-slot=settings-map-page]")!
const shows = (text: string) => until(() => document.body.textContent?.includes(text), text)
const button = (name: string, root: ParentNode = document) =>
  until(
    () =>
      [...root.querySelectorAll<HTMLElement>("button:not(:disabled), a")].find((b) => b.textContent?.trim() === name),
    `the button ${name}`,
  )
const dialog = () => until(() => document.querySelector("[role=dialog], [role=alertdialog]"), "the dialog")

async function type(field: HTMLInputElement, text: string) {
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(field, text)
  field.dispatchEvent(new Event("input", { bubbles: true }))
  await settle()
}
const input = (at: number) => until(() => page().querySelectorAll<HTMLInputElement>("input")[at], `the field ${at}`)

const ownDomain = (problems: string[] = [], more: object = {}) => {
  settings = { "server.origin": "https://popcan.example.com", "server.pagesOrigin": "https://pages.example.com" }
  address = {
    ...address,
    panel: { address: "https://popcan.example.com", check: { at: 1, problems, ...more } },
    pages: { address: "https://pages.example.com", check: { at: 1, problems: [] } },
  } as AddressAddressNow
}

for (const narrow of [false, true])
  test(`without an address both ways to get one stand there, ${narrow ? "narrow" : "wide"}`, async () => {
    await open("/settings/address", narrow)
    await shows(t("settings.address.off.home"))
    expect(page().textContent).toContain("http://192.168.1.20:8080")
    await click(await until(() => page().querySelector('a[href="/settings/address/own"]'), "the own domain"))
    await shows(t("settings.address.form.text"))
  })

test("a server without containers offers no tunnel", async () => {
  tunnel = { ...tunnel, state: "unavailable" }
  await open("/settings/address")
  await shows(t("settings.address.noTunnel"))
  expect(page().querySelector('a[href="/settings/address/cloudflare"]')).toBeNull()
})

test("the form names each mistake and saves the pages before a name moves", async () => {
  ownDomain()
  await open("/settings/address/own")
  await type(await input(0), "popcan.example.com")
  await type(await input(1), "https://localhost")
  await click(await button(t("settings.address.form.save")))
  await shows(t("settings.address.form.panel.wrong"))
  await shows(t("settings.address.form.pages.here"))
  expect(asked).toEqual([])
  await type(await input(0), "https://pages.example.com")
  await type(await input(1), "https://web.example.com")
  await click(await button(t("settings.address.form.save")))
  await until(() => location.pathname === "/settings/address", "the address")
  expect(asked.filter((x) => x.path.startsWith("settings/")).map((x) => [x.path, x.body])).toEqual([
    ["settings/server.pagesOrigin", { value: "" }],
    ["settings/server.origin", { value: "https://pages.example.com" }],
    ["settings/server.pagesOrigin", { value: "https://web.example.com" }],
  ])
})

const PROBLEMS = {
  unreachable: "unreachable",
  otherPort: "panelPort",
  otherHost: "otherHost",
  noTls: "noTls",
  noLive: "noLive",
  proxyUnset: "proxyUnset",
  proxySilent: "proxySilent",
} as const

for (const [problem, id] of Object.entries(PROBLEMS))
  test(`what the check found has its words and its next step: ${problem}`, async () => {
    ownDomain([problem], { host: "other.example.com", proxy: "192.0.2.7" })
    await open("/settings/address")
    const values = {
      host: "popcan.example.com",
      came: "other.example.com",
      proxy: "192.0.2.7",
      port: "8080",
      pagesPort: "8081",
    }
    await shows(t(`settings.address.fail.${id}.title`, values))
    await shows(t(`settings.address.fail.${id}.means`, values))
    await button(t("settings.address.check.again"))
    if (problem !== "proxyUnset") return
    await click(await button(t("settings.address.check.trust", { proxy: "192.0.2.7" })))
    await until(() => settings["server.proxy"] === "192.0.2.7", "the proxy")
  })

test("turning off clears the address of Popcan last", async () => {
  ownDomain()
  await open("/settings/address")
  await click(await button(t("settings.address.own.off")))
  await click(await button(t("settings.address.own.off"), await dialog()))
  await until(() => settings["server.origin"] === "", "the end")
  expect(asked.map((x) => x.path)).toEqual(["settings/server.pagesOrigin", "settings/server.origin"])
})

async function toNames() {
  await click(await button(t("settings.address.cf.understand")))
  await type(await input(0), "token")
  await click(await button(t("settings.address.cf.token.next")))
}

for (const narrow of [false, true])
  test(`a pasted token leads to two names and the tunnel, ${narrow ? "narrow" : "wide"}`, async () => {
    answers["POST tunnel/zones"] = () => refuse("rights")
    await open("/settings/address/cloudflare", narrow)
    await shows(t("settings.address.cf.step", { step: "1" }))
    await toNames()
    await shows(t("settings.address.cf.error.rights"))
    answers["POST tunnel/zones"] = () => json([])
    await click(await button(t("settings.address.cf.token.next")))
    await shows(t("settings.address.cf.none.title"))
    answers["POST tunnel/zones"] = () => json([{ id: "z", name: "example.com" }])
    await button(t("settings.address.cf.none.again"))
    await click(await button(t("settings.address.cf.none.paste")))
    await type(await input(0), "token-2")
    await click(await button(t("settings.address.cf.token.next")))
    await shows(t("settings.address.cf.names.result", { address: "https://popcan.example.com" }))
    answers["POST tunnel/connect"] = () => refuse("taken", "body.pages")
    await click(await button(t("settings.address.cf.names.make")))
    await shows(t("settings.address.cf.error.taken"))
    expect((await input(1)).getAttribute("aria-invalid")).toBe("true")
    await type(await input(1), "")
    answers["POST tunnel/connect"] = () => {
      tunnel = { ...tunnel, state: "connected", panel: "popcan.example.com" }
      return json(tunnel)
    }
    await click(await button(t("settings.address.cf.names.make")))
    await shows(t("settings.address.cf.done.title"))
    expect(asked.at(-1)?.body).toEqual({ token: "token-2", zone: "z", panel: "popcan" })
  })

test("a tunnel that was not made says why and starts again", async () => {
  tunnel = { ...tunnel, failed: { doing: "connect", code: "helper", at: 1 } }
  await open("/settings/address")
  await click(await button(t("settings.address.notMade.why")))
  await shows(t("settings.address.cf.error.helper"))
  await click(await button(t("common.action.retry")))
  await shows(t("settings.address.cf.token.title"))
})

test("a token Cloudflare turns away is asked for anew when disconnecting", async () => {
  tunnel = { ...tunnel, state: "connected", panel: "popcan.example.com" }
  await open("/settings/address")
  answers["POST tunnel/disconnect"] = () => refuse("token")
  await click(await button(t("settings.address.cf.off.open")))
  await click(await button(t("settings.address.cf.off.open"), await dialog()))
  await shows(t("settings.address.cf.again.title"))
  answers["POST tunnel/disconnect"] = () => {
    tunnel = { state: "off", tokenUrl: "" }
    return json(tunnel)
  }
  await click(await button(t("settings.address.cf.leave.do")))
  await shows(t("settings.address.off.home"))
  expect(asked.at(-1)?.body).toEqual({ leave: true })
})

test("the page asks before a key that was not copied is left behind", async () => {
  ownDomain()
  answers["POST tokens"] = () => json({ id: "k", token: "example-key" })
  await open("/settings/address")
  navigate("/settings/address/claude")
  await shows("https://popcan.example.com/mcp")
  await click(await button(t("settings.address.programs.key.make")))
  await shows("Bearer example-key")
  navigate("/settings/address")
  await shows(t("settings.address.leave.title"))
  expect(location.pathname).toBe("/settings/address/claude")
  await click(await button(t("settings.address.leave.stay")))
  await until(() => !document.querySelector("[role=alertdialog]"), "the key again")
  history.back()
  await shows(t("settings.address.leave.title"))
  expect(location.pathname).toBe("/settings/address/claude")
  await click(await button(t("settings.address.leave.do")))
  await until(() => location.pathname === "/settings/address", "the address")
})

test("Claude is told what its address lacks, another program is not", async () => {
  await open("/settings/address/claude")
  await shows(t("settings.address.claude.none.line"))
  await click(
    await until(
      () =>
        [...page().querySelectorAll<HTMLElement>("[role=radio]")].find(
          (r) => r.textContent === t("settings.address.programs.other.line"),
        ),
      "the other program",
    ),
  )
  await shows("http://192.168.1.20:8080/mcp")
})

test("a key is taken back by name", async () => {
  ownDomain()
  tokens = [{ id: "k1", name: "claude.ai", mode: "lite", scopes: ["mcp.use"], created: 1, whileUsed: true }]
  answers["DELETE tokens/k1"] = () => {
    tokens = []
    return new Response(null, { status: 204 })
  }
  await open("/settings/address/claude", true)
  await click(await button(t("settings.address.programs.take")))
  await shows(t("settings.address.programs.takeClaude"))
  await click(await button(t("settings.address.programs.take"), await dialog()))
  await button(t("settings.address.programs.key.make"))
})

test("a save that broke off goes on from what the server has by then", async () => {
  ownDomain()
  await open("/settings/address/own")
  await type(await input(0), "https://new.example.com")
  await type(await input(1), "https://web.example.com")
  let reads = 0
  answers["PUT settings/server.pagesOrigin"] = () => {
    delete answers["PUT settings/server.pagesOrigin"]
    answers["GET settings"] = () => {
      reads++
      return json(
        Object.entries(settings).map(([key, value]) => ({ key, value, kind: "string", group: "x", isSet: true })),
      )
    }
    return json({ detail: "no" }, 500)
  }
  await click(await button(t("settings.address.form.save")))
  await until(() => reads > 0, "the settings read again")
  await settle()
  expect(settings["server.origin"]).toBe("https://new.example.com")
  await type(await input(0), "https://popcan.example.com")
  await click(await button(t("settings.address.form.save")))
  await until(() => location.pathname === "/settings/address", "the address")
  expect(settings).toMatchObject({
    "server.origin": "https://popcan.example.com",
    "server.pagesOrigin": "https://web.example.com",
  })
})

test("a page whose answer does not come offers to ask again", async () => {
  answers["GET address"] = () => json({ detail: "no" }, 500)
  await open("/settings/address")
  const again = await button(kitProps.loadError.retryLabel)
  delete answers["GET address"]
  await click(again)
  await shows(t("settings.address.off.home"))
})

test("the page for apps is there only while apps on the server are on", async () => {
  await open("/settings/address")
  await shows(t("settings.address.off.home"))
  expect(page().textContent).not.toContain(t("settings.map.addressApps.label"))
})

test("the owner reads why apps cannot be opened yet", async () => {
  names({ problems: ["port"], apps: [{ app: "notes", title: "Notes", state: "none" }] })
  await open("/settings/address")
  await click(
    await until(() => page().querySelector<HTMLElement>("a[href='/settings/address/apps']"), "the link to the apps"),
  )
  await shows(t("settings.address.apps.off"))
  await shows(t("settings.address.apps.problem.port"))
  await shows(t("settings.address.apps.none"))
})

test("apps get names through the tunnel with one click, and the owner sees which is missing", async () => {
  names({ zone: "example.com", apps: [{ app: "notes", title: "Notes", state: "none" }] })
  await open("/settings/address/apps")
  answers["PUT tunnel/apps"] = () => {
    names({
      way: "cloudflare",
      zone: "example.com",
      below: "example.com",
      problems: ["token"],
      apps: [
        { app: "notes", title: "Notes", state: "ready", address: "https://notes.example.com" },
        { app: "photos", title: "Photos", state: "taken", taken: "photos.example.com" },
        { app: "wiki", title: "Wiki", state: "making" },
      ],
    })
    return new Response(null, { status: 204 })
  }
  answers["POST tunnel/apps/again"] = () => refuse("rights")
  await click(await button(t("settings.address.apps.cf.give")))
  expect(asked).toContainEqual({ path: "tunnel/apps", method: "PUT", body: { on: true } })
  await shows("https://notes.example.com")
  await shows(t("settings.address.apps.lost", { host: "photos.example.com" }))
  await shows(t("settings.address.apps.making"))
  await shows(t("settings.address.apps.problem.token"))
  await click(await button(t("settings.address.apps.again")))
  expect(asked).toContainEqual({ path: "tunnel/apps/again", method: "POST", body: {} })
  await click(await button(t("settings.address.apps.cf.take")))
  await shows(t("settings.address.apps.cf.takeText", { below: "example.com" }))
})

test("at home the owner reads at which number apps open, and what keeps them shut", async () => {
  names({ way: "ports", example: "http://192.168.1.20:8101" })
  await open("/settings/address/apps")
  await shows("for example http://192.168.1.20:8101. This works on every device in your home network, not outside it.")
  app?.unmount()
  names({ problems: ["ports"], used: 8105 })
  await open("/settings/address/apps")
  await shows("uses the number 8105")
  app?.unmount()
  names({ problems: ["public"] })
  await open("/settings/address/apps")
  await shows("Apps stay closed here, because others could read your passwords on the way.")
  await click(await button("Set up a secure address"))
  await shows(t("settings.address.off.home"))
})

test("what a check of an app found is said beside it", async () => {
  names({
    way: "own",
    below: "apps.example.com",
    port: 8085,
    apps: [
      {
        app: "notes",
        title: "Notes",
        state: "ready",
        address: "https://notes.apps.example.com",
        check: { at: 1, problems: ["otherPort"] },
      },
    ],
  })
  await open("/settings/address/apps")
  await shows(t("settings.address.apps.wrongPort", { host: "notes.apps.example.com", port: "8085" }))
  answers["POST address/checks"] = () => json({ ticket: "chk", url: "ws://127.0.0.1:1/" })
  await click(await button(t("settings.address.check.run")))
  expect(asked).toContainEqual({ path: "address/checks", method: "POST", body: { kind: "app", app: "notes" } })
})
