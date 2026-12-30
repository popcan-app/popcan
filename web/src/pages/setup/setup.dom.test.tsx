import { afterEach, expect, test } from "bun:test"
import { useState } from "react"
import type { AgreementOverview, AgreementView, SetupProgress, StateOutBody } from "../../api/api.gen"
import { backupsServer } from "../../testing/backups"
import { button, byText, click, goTo, heading, mount, resize, type, until, type Mounted } from "../../testing/dom"
import { Refusal, serve, type Route } from "../../testing/server"
import { fakeAudio, speechServer } from "../../testing/speech"

const { default: SetupPage } = await import(".")
const { default: ChangedAgreements } = await import("./changed")

const NAMES = ["languages", "access", "services", "backups", "agent", "allow", "stash"] as const
type Name = (typeof NAMES)[number]

const SETTINGS: Record<string, string> = {
  "a11y.mode": "off",
  "a11y.reading": "hidden",
  "a11y.view": "video",
  "a11y.density": "comfortable",
  "a11y.contrast": "system",
  "a11y.reduceMotion": "system",
  "network.mitm": "true",
  "apps.grantAll": "true",
  "agent.enabled": "false",
  "agent.consent": "false",
}

function service(name: "microg" | "store", over: Partial<AgreementView> = {}): AgreementView {
  return { service: name, version: 1, text: `${name}V1`, on: false, pending: true, state: "off", ...over }
}

const PHRASE = "amber basket canal drift ember forest garden harbour island jacket kettle ladder"

const last = (path: string) => path.slice(path.lastIndexOf("/") + 1)

/** A server with the same rules as Popcan's for the first setup. */
function popcan(over: Record<string, Route> = {}, owner = false) {
  const settings = new Map(Object.entries(SETTINGS))
  const done = new Map<Name, string | undefined>()
  const agreements: AgreementOverview = {
    services: [service("microg"), service("store")],
    consents: (["apps", "stash"] as const).map((id) => ({ id, version: 1, text: `${id}V1`, pending: true })),
    pending: true,
    leftover: false,
  }
  const phone: SetupProgress["phone"] = { off: true, ready: false }
  const words = { kept: false }
  const session: StateOutBody = { signedIn: owner, hasOwner: owner, hasPassword: owner, passkeys: 0, name: "Alex" }
  const progress = () => ({
    steps: NAMES.map((step) => ({
      step,
      done: done.has(step),
      doneAt: done.has(step) ? 1 : undefined,
      answer: done.get(step),
    })),
    finished: done.size === NAMES.length,
    agentReady: done.get("agent") === "none",
    phone,
  })
  const routes: Record<string, Route> = {
    "POST /session/setup/check": () => ({
      ok: true,
      server: {
        ok: true,
        android: true,
        engine: true,
        memory: true,
        disk: true,
        cores: 4,
        memoryMiB: 8192,
        freeMiB: 98_304,
      },
    }),
    "POST /session/setup": () => {
      Object.assign(session, { signedIn: true, hasOwner: true })
      return {}
    },
    "GET /setup": progress,
    "GET /settings": () => [...settings].map(([key, value]) => ({ key, value })),
    "GET /agreements": () => agreements,
    "POST /agreements": (body) => {
      const { choices = [], consents = [] } = body as {
        choices?: { service: string; on: boolean; version?: number }[]
        consents?: { id: string }[]
      }
      agreements.services = agreements.services.map((s) => {
        const c = choices.find((x) => x.service === s.service)
        return c
          ? { ...s, on: c.on, pending: false, acceptedVersion: c.version ?? s.acceptedVersion, acceptedAt: 1 }
          : s
      })
      agreements.consents = agreements.consents.map((c) =>
        consents.some((x) => x.id === c.id) ? { ...c, pending: false } : c,
      )
      return agreements
    },
    "GET /agent/connections": () => [],
    "GET /link": () => ({ enabled: true, identity: true, wordsKept: words.kept }),
    "GET /stats": () => ({ on: true, erasing: false, firstAt: 1 }),
    "POST /link/id/words": () => ({ id: "pop1sample", shortId: "x", phrase: PHRASE }),
    "POST /link/id/kept": () => void (words.kept = true),
    "GET /device": () => ({ state: phone.off ? "stopped" : "starting", desired: phone.off ? "stopped" : "running" }),
    "POST /device/start": () => {
      phone.off = false
      return {}
    },
    ...backupsServer({
      key: { id: "k1", created: 1, saved: false, broken: false },
      status: { light: 60_000_000, full: 200 * 1024 ** 2 },
    }).routes,
    "GET /mail/accounts": () => ({ items: [] }),
    "GET /numbers": () => ({ lines: [] }),
    ...speechServer().routes,
    ...over,
  }
  routes["PUT /settings/*"] = (body, { path }) => void settings.set(last(path), (body as { value: string }).value)
  routes["PUT /setup/steps/*"] = (body, { path }) => {
    done.set(last(path) as Name, (body as { answer?: string }).answer)
    return progress()
  }
  return { server: serve(routes), settings, done, phone, session, agreements, words }
}

let app: Mounted | undefined
let stop: (() => void) | undefined

afterEach(() => {
  app?.unmount()
  app = undefined
  stop?.()
  goTo("/")
  resize(1280)
})

function open(p: ReturnType<typeof popcan>, path: string) {
  stop = p.server.stop
  goTo(path)
  function Page() {
    const [session, setSession] = useState({ ...p.session })
    return <SetupPage session={session} onSession={() => setSession({ ...p.session })} />
  }
  app = mount(<Page />)
}

const input = (name: string, title: string) =>
  until(
    () => document.querySelector<HTMLInputElement>(`input[name="${name}"][aria-label="${title}"]`),
    `${name} ${title}`,
  )

for (const width of [1440, 390])
  test(`a new owner goes from the link to Home at ${width}`, async () => {
    resize(width)
    const p = popcan()
    open(p, "/setup#token")
    await heading(/Your Android phone, on your own server$/)
    expect(document.body.textContent).toContain("4 cores")
    await click(await button("Start"))

    await heading(/Create your account$/)
    await type("[name=name]", "Alex")
    await type("[name=password]", "short")
    await click(await button("Create account"))
    await until(() => document.body.textContent?.includes("Use at least 10 characters."), "too short")
    expect(p.server.sent("POST", "/session/setup")).toEqual([])
    await type("[name=password]", "four calm green kettles")
    await click(await button("Create account"))

    await heading(/Which languages do you speak\?$/)
    await click(await button("Continue"))
    await heading(/Make Popcan fit you$/)
    expect(p.server.sent("POST", "/session/setup")).toEqual([
      { token: "token", name: "Alex", password: "four calm green kettles" },
    ])
    expect(window.location.hash).toBe("")
    await until(() => p.settings.has("server.timeZone"), "the time zone")
    expect(p.settings.get("server.timeZone")).toBe(new Intl.DateTimeFormat().resolvedOptions().timeZone)
    await until(() => document.querySelector("input[name=profile]"), "the answers")
    await click(await input("profile", "Screen reader"))
    await until(() => byText("p", "Reading the screen: Visible"), "visible")
    await click(await button("Continue"))

    await heading(/Which services should it have\?$/)
    expect(p.settings.get("a11y.view")).toBe("text")
    expect(p.settings.get("a11y.reading")).toBe("visible")
    await click(await button("Turn on the phone"))
    await until(() => byText("[role=dialog] h2", /Google services 1 of 2/), "the first agreement")
    expect(p.server.sent("POST", "/agreements")).toEqual([])
    await click(await button("Agree and turn on"))
    await until(() => byText("[role=dialog] h2", /Popcan Store 2 of 2/), "the second agreement")
    await click(await button("Leave it off"))

    await heading(/Turning on your phone$/)
    expect(p.server.sent("POST", "/agreements")).toEqual([
      {
        choices: [
          { service: "microg", on: true, version: 1 },
          { service: "store", on: false },
        ],
      },
    ])
    expect(p.phone.off).toBe(false)
    await click(await button("Go on while it starts"))

    await heading(/How often should Popcan back up\?$/)
    await until(() => byText("label", /About 200 MB for Popcan/), "the size")
    await click(await input("backups", "Full"))
    await click(await button("Continue"))
    await heading(/Save this key$/)
    expect(p.done.has("backups")).toBe(false)
    expect(p.server.sent("PUT", "/backups-plan")).toEqual([
      { preset: "full", schedule: "0 18 * * *", places: ["here"] },
    ])
    await until(() => document.querySelector("code"), "the key")
    await click(await until(() => byText("button", "Later"), "later"))

    await heading(/Let an AI agent use the phone\?$/)
    await click(await button("Continue"))
    await until(() => byText("[role=dialog] h2", /Apps have their own rules/), "the rules")
    await click(await button("Agree"))
    await until(() => byText("[role=alert]", /needs both/), "both ticks")
    expect(p.settings.get("agent.consent")).toBe("false")
    await click(await input("own", "I am responsible for what my agents do"))
    await click(await input("send", "Send what the agent sees to Anthropic"))
    await click(await button("Agree"))

    await heading(/What do you allow\?$/)
    expect(p.done.get("agent")).toBe("anthropic")
    expect(p.settings.get("agent.consent")).toBe("true")
    const switches = [...document.querySelectorAll("[role=switch]")]
    expect(switches.map((s) => s.getAttribute("aria-checked"))).toEqual(["true", "true"])
    await until(() => byText("p", /numbers about its use, never contents/), "the line about statistics")
    await click(await button("See what is sent"))
    await until(() => byText("[role=dialog] h3", "What is never sent"), "what is never sent")
    expect(document.querySelector("[role=dialog] pre")?.textContent).toContain("phone.watch_minutes")
    await click(await button("Got it"))
    await click(switches[1]!)
    await click(await button("Continue"))

    await heading(/Stash keeps logins for your agents$/)
    expect(p.settings.get("network.mitm")).toBe("true")
    expect(p.settings.get("apps.grantAll")).toBe("false")
    await click(await button("Continue"))
    await until(() => byText("[role=alert]", "Tick this to go on."), "the tick")
    expect(p.done.has("stash")).toBe(false)
    await click(document.querySelector("input[name=stash]")!)
    await click(await button("Continue"))

    await heading(/You are set, Alex$/)
    await button(/^Save your backup key/)
    await button(/^Add your API key/)
    await button(/^Open Popcan from anywhere/)
    expect(byText("button", /^Choose how Popcan Store/)).toBeUndefined()
    await until(() => byText("li", /harbour/), "the 12 words")
    await click(await button("I kept them"))
    await until(() => !byText("h2", "Your popcan.app ID"), "the words are gone")
    expect(p.words.kept).toBe(true)
    await click(await button("Go to Home"))
    expect(window.location.pathname).toBe("/")
  }, 20_000)

test("a server without what Android needs says what is missing and can go on", async () => {
  const p = popcan({
    "POST /session/setup/check": () => ({
      ok: true,
      server: { ok: false, android: false, engine: true, memory: true, disk: true, cores: 2, memoryMiB: 0, freeMiB: 0 },
    }),
  })
  open(p, "/setup#token")
  await heading(/Your server cannot run Android yet$/)
  expect(document.body.textContent).toContain("sh popcan-main/host/setup.sh")
  await button("Check again")
  await click(await button("Go on without the phone"))
  await heading(/Create your account$/)
})

test("dead setup links say which one it is", async () => {
  for (const [code, title] of [
    ["link-used", "This link was already used"],
    ["link-expired", "This link has expired"],
    ["", "This link does not work"],
  ] as const) {
    const p = popcan({ "POST /session/setup/check": () => new Refusal(400, { code }) })
    open(p, `/setup#dead-${code}`)
    await heading(title)
    app?.unmount()
    p.server.stop()
  }
  app = undefined
})

test("an owner who left finds the open step, and Finish later lists the rest", async () => {
  const p = popcan({}, true)
  p.done.set("languages", undefined)
  p.done.set("access", undefined)
  open(p, "/setup")
  await heading(/Which services should it have\?$/)
  await until(() => byText("button", "Finish later"), "later")
  await click(await button("Finish later"))
  await heading(/Finish when you like$/)
  await until(() => byText("h2", "5 steps are open"), "the list")
  expect(byText("button", /^Turn on your phone/)).toBeUndefined()
  await click(await button(/^Passwords/))
  await heading(/Stash keeps logins for your agents$/)
})

test("a phone that cannot start is named, tried again and may wait", async () => {
  const p = popcan({ "POST /device/start": () => new Refusal(503) }, true)
  Object.assign(p.phone, { off: false, code: "host" })
  for (const name of NAMES) p.done.set(name, name === "agent" ? "none" : undefined)
  open(p, "/setup?step=power")
  await heading(/Your phone cannot start yet$/)
  await click(await button("Check again"))
  await until(() => p.server.sent("POST", "/device/start").length === 1, "a try")
  await click(await button("Go on without the phone"))
  await heading(/Almost set, Alex$/)
  await button(/^Turn on your phone/)
})

test("a download ahead of the first start is preparation, and unpacking is no slow connection", async () => {
  const p = popcan({}, true)
  const download = { state: "downloading", bytes: 50, total: 200, since: 1, movedAt: 1 } as const
  Object.assign(p.phone, { download })
  open(p, "/setup?step=power")
  await heading(/Your phone is off$/)
  await until(() => byText("div", /^Popcan already downloads Android/), "the preparation")
  const bar = await until(() => document.querySelector("[role=progressbar]"), "the bar")
  expect(bar.getAttribute("aria-valuenow")).toBe("25")
  expect(byText("li", /^Starting it/)).toBeUndefined()
  Object.assign(p.phone, { off: false, download: { ...download, bytes: 200, unpacking: true } })
  await click(await button("Turn on the phone"))
  await until(() => byText("div", /^Android has arrived and is being unpacked/), "the unpacking")
})

test("an agreement replaced while the setup was open has to be read again", async () => {
  const p = popcan({ "POST /agreements": () => new Refusal(409) }, true)
  p.agreements.services = p.agreements.services.map((s) => ({ ...s, acceptedVersion: 1, acceptedAt: 1, on: true }))
  open(p, "/setup?step=services")
  await heading(/Which services should it have\?$/)
  await until(() => byText("button", "Agreed. Read again"), "agreed before")
  p.agreements.services = p.agreements.services.map((s) => ({ ...s, version: 2 }))
  await click(await button("Turn on the phone"))
  await until(() => byText("[role=alert]", /The agreement has changed meanwhile/), "said")
  await until(() => byText("button", "Read the agreement"), "to read again")
  await click(await button("Turn on the phone"))
  await until(() => byText("[role=dialog] h2", /Google services 1 of 2/), "the new text")
  expect(p.done.has("services")).toBe(false)
})

test("a key the provider refuses stays on the step", async () => {
  const p = popcan({ "POST /agent/connections": () => new Refusal(422, { code: "key-refused" }) }, true)
  p.agreements.consents = p.agreements.consents.map((c) => ({ ...c, pending: false }))
  p.done.set("agent", "openai")
  open(p, "/setup?step=agent")
  await heading(/Let an AI agent use the phone\?$/)
  await type("[name=apiKey]", "sample")
  await click(await button("Continue"))
  await until(() => byText("[data-slot=field-error]", /OpenAI did not accept this key/), "refused")
  await heading(/Let an AI agent use the phone\?$/)
  await click(await input("agent", "Not now"))
  await click(await button("Continue"))
  await until(() => p.done.get("agent") === "none", "no agent")
})

test("changed agreements are answered one by one", async () => {
  const p = popcan({}, true)
  p.agreements.services = p.agreements.services.map((s) => ({ ...s, version: 2, acceptedVersion: 1, acceptedAt: 1 }))
  stop = p.server.stop
  let done = 0
  app = mount(<ChangedAgreements overview={p.agreements} onDone={() => done++} />)
  await heading("Two agreements have changed")
  await click(await button("Agree and turn on"))
  await until(() => byText("h2", /Popcan Store 2 of 2/), "the second")
  expect(p.server.sent("POST", "/agreements")).toEqual([{ choices: [{ service: "microg", on: true, version: 2 }] }])
  await click(await button("Leave it off"))
  await heading("That is all")
  expect(document.body.textContent).toContain("Popcan Store: off.")
  await click(await button("Go to Home"))
  expect(done).toBe(1)
})

test("an agreement that changed again has to be read anew", async () => {
  const p = popcan({ "POST /agreements": () => new Refusal(409) }, true)
  p.agreements.services = [service("microg", { version: 2, acceptedVersion: 1, acceptedAt: 1 })]
  stop = p.server.stop
  app = mount(<ChangedAgreements overview={p.agreements} onDone={() => undefined} />)
  await heading("One agreement has changed")
  await click(await button("Agree and turn on"))
  await heading("This page is out of date")
  await click(await button("Load the new text"))
  await heading("One agreement has changed")
})

test("another link opened in the same tab is checked too", async () => {
  const p = popcan()
  const ok = p.server
  ok.stop()
  const checked = serve({
    "POST /session/setup/check": (body) =>
      (body as { token: string }).token === "new"
        ? { ok: true, server: { ok: true, cores: 4, memoryMiB: 0, freeMiB: 0 } }
        : new Refusal(400, { code: "link-expired" }),
  })
  open({ ...p, server: checked }, "/setup#old")
  await heading("This link has expired")
  goTo("/setup#new")
  window.dispatchEvent(new Event("hashchange"))
  await heading(/Your Android phone, on your own server$/)
})

test("the ticks of the rules are given anew for another provider", async () => {
  const p = popcan({}, true)
  open(p, "/setup?step=agent")
  await heading(/Let an AI agent use the phone\?$/)
  await click(await button("Read the rules"))
  await click(await input("own", "I am responsible for what my agents do"))
  await click(await input("send", "Send what the agent sees to Anthropic"))
  await click(await button("Agree"))
  await button("Agreed. Read again")
  await click(await until(() => byText("[role=radio]", "OpenAI"), "OpenAI"))
  await click(await button("Read the rules"))
  expect((await input("send", "Send what the agent sees to OpenAI")).checked).toBe(false)
  expect((await input("own", "I am responsible for what my agents do")).checked).toBe(false)
})

test("choices under Display made quickly are all kept", async () => {
  let free: (() => void) | undefined
  const wait = new Promise<void>((resolve) => (free = resolve))
  const p = popcan({}, true)
  open(p, "/setup?step=access")
  await until(() => document.querySelector("input[name=profile]"), "the answers")
  const real = globalThis.fetch
  globalThis.fetch = (async (...args: Parameters<typeof fetch>) => {
    if (args[1]?.method === "PUT") await wait
    return real(...args)
  }) as typeof fetch
  await click(await button("Display"))
  await click(await until(() => byText("[role=radio]", "Large"), "Large"))
  await click(await until(() => byText("[role=radio]", "More"), "More"))
  free?.()
  await until(() => p.settings.get("a11y.contrast") === "more", "contrast")
  expect(p.settings.get("a11y.density")).toBe("large")
  globalThis.fetch = real
})

test("answers of the owner's own are not replaced by leaving the step", async () => {
  const p = popcan({}, true)
  p.settings.set("agents.spend", "never")
  open(p, "/setup?step=allow")
  await until(() => byText("p", /You have answers of your own now/), "the note")
  await click(await button("Continue"))
  await until(() => p.done.has("allow"), "left")
  expect(p.settings.get("agents.spend")).toBe("never")
})

for (const [provider, title, text] of [
  ["openai", "Check your AI provider", "The last try with your key did not work."],
  ["compatible", "Check your own server", "The last try with your server did not work."],
] as const)
  test(`Ready says that the last try of ${provider} did not work`, async () => {
    const p = popcan(
      { "GET /agent/connections": () => [{ id: "c", kind: "model", provider, testedAt: 1, testOk: false }] },
      true,
    )
    for (const step of NAMES) p.done.set(step, step === "agent" ? provider : undefined)
    open(p, "/setup?step=done")
    await until(() => document.body.textContent?.includes(text), text)
    expect(document.body.textContent).toContain(title)
  })

for (const [browser, shown] of [
  ["Mozilla/5.0 (Macintosh)", true],
  ["Mozilla/5.0 (X11; Linux x86_64)", false],
] as const)
  test(`the way into a virtual machine on a Mac is ${shown ? "" : "not "}shown to ${browser}`, async () => {
    const agent = Object.getOwnPropertyDescriptor(navigator, "userAgent")
    Object.defineProperty(navigator, "userAgent", { value: browser, configurable: true })
    try {
      open(popcan(), "/setup")
      await heading(/This link does not work$/)
      expect(document.body.textContent?.includes("limactl shell popcan sudo -i")).toBe(shown)
    } finally {
      if (agent) Object.defineProperty(navigator, "userAgent", agent)
      else Reflect.deleteProperty(navigator, "userAgent")
    }
  })

async function languages(tags: readonly string[], work: () => Promise<void>) {
  const real = Object.getOwnPropertyDescriptor(navigator, "languages")
  Object.defineProperty(navigator, "languages", { value: tags, configurable: true })
  try {
    await work()
  } finally {
    if (real) Object.defineProperty(navigator, "languages", real)
    else Reflect.deleteProperty(navigator, "languages")
  }
}

const pressed = (name: string) => until(() => document.querySelector(`[aria-label="${name}"]`), name)

for (const width of [1440, 390])
  test(`the languages of the browser are proposed, changed and downloaded at ${width}`, () =>
    languages(["en-US", "lt"], async () => {
      resize(width)
      const speech = speechServer()
      const audio = fakeAudio(speech.played)
      const p = popcan(speech.routes, true)
      open(p, "/setup?step=languages")
      const own = await until(() => document.querySelector("ul[aria-label='Your languages']"), "the proposal")
      expect([...own.querySelectorAll("[lang]")].map((e) => [e.getAttribute("lang"), e.textContent])).toEqual([
        ["en", "English"],
        ["lt", "Lietuvių"],
      ])
      await until(() => byText("p", /^We took these from your browser\. 192 MB, .* 9 languages/), "the size")
      await click(await pressed("Play a sample of the English voice"))
      expect(speech.played).toEqual(["/api/v1/speech/voices/en-1/sample"])
      audio.stop()
      await click(await button("Add a language"))
      await type("[role=dialog] input", "cymraeg")
      await click(await until(() => byText("[role=dialog] li button", /^Cymraeg/), "Welsh"))
      await click(await pressed("Remove English"))
      await until(() => byText("p", /^159 MB, downloaded while you go on/), "the new size")
      expect(p.server.sent("POST", "/speech/languages")).toEqual([])
      await click(await button("Continue"))
      await heading(/Make Popcan fit you$/)
      expect(p.server.sent("POST", "/speech/languages")).toEqual([
        { choices: [{ language: "lt", understand: true, voice: "lt-1" }, { language: "cy" }] },
      ])
      expect(p.done.has("languages")).toBe(true)
    }))

test("Not now leaves the languages and downloads nothing", () =>
  languages(["en"], async () => {
    const p = popcan({}, true)
    open(p, "/setup?step=languages")
    await pressed("Your languages")
    await click(await button("Not now"))
    await heading(/Make Popcan fit you$/)
    expect(p.done.has("languages")).toBe(true)
    expect(p.server.sent("POST", "/speech/languages")).toEqual([])
  }))

test("terms of a proposed voice are shown first, and refusing them takes another voice", () =>
  languages(["uk"], async () => {
    const p = popcan({}, true)
    open(p, "/setup?step=languages")
    await until(() => byText("li", /Voice Vira/), "the proposal")
    await click(await button("Continue"))
    await until(() => byText("[role=dialog] [role=region]", "Do no harm with this voice."), "the terms")
    expect(p.server.sent("POST", "/speech/languages")).toEqual([])
    await click(await button("Choose another voice"))
    await until(() => byText("li", /Voice Lada/), "the other voice")
    await click(await button("Continue"))
    await heading(/Make Popcan fit you$/)
    expect(p.server.sent("POST", "/speech/languages")).toEqual([
      { choices: [{ language: "uk", understand: true, voice: "uk-1" }] },
    ])
  }))

test("accepted terms go with the download", () =>
  languages(["uk"], async () => {
    const p = popcan({}, true)
    open(p, "/setup?step=languages")
    await until(() => byText("li", /Voice Vira/), "the proposal")
    await click(await button("Continue"))
    await click(await button("I agree, download"))
    await heading(/Make Popcan fit you$/)
    expect(p.server.sent("POST", "/speech/languages")).toEqual([
      { choices: [{ language: "uk", understand: true, voice: "uk-2" }], terms: ["fair-use"] },
    ])
  }))

test("a server that cannot propose languages does not hold the setup", async () => {
  const p = popcan({ "POST /speech/plan": () => new Refusal(503, { code: "engine" }) }, true)
  open(p, "/setup?step=languages")
  await until(() => byText("p", /^Popcan cannot show its languages now/), "said")
  await click(await button("Continue"))
  await heading(/Make Popcan fit you$/)
  expect(p.done.has("languages")).toBe(true)
})

const finished = (over: Record<string, Route>) => {
  const p = popcan(over, true)
  for (const name of NAMES) p.done.set(name, name === "agent" ? "none" : undefined)
  open(p, "/setup?step=done")
  return p
}

test("words that need a new sign-in are shown after one", async () => {
  await Bun.sleep(500)
  let old = true
  finished({
    "POST /link/id/words": () => (old ? new Refusal(428) : { id: "x", shortId: "x", phrase: PHRASE }),
    "GET /session": () => ({ signedIn: true, hasOwner: true, hasPassword: true, passkeys: 0 }),
    "POST /session/password": () => {
      old = false
      return {}
    },
  })
  await click(await button("Show the 12 words"))
  await type("[role=dialog] input[type=password]", "four calm green kettles")
  document.querySelector("[role=dialog] form")?.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }))
  await until(() => byText("li", /harbour/), "the 12 words")
})

test("the 12 words can wait, and the page says where they are", async () => {
  const p = finished({})
  await until(() => byText("li", /harbour/), "the 12 words")
  await click(await button("Later"))
  await until(() => byText("p", "You find them in Settings, under popcan.app."), "where they are")
  expect(document.body.textContent).not.toContain("harbour")
  expect(p.words.kept).toBe(false)
})

test("without an ID the last page says so, and with popcan.app off it says nothing", async () => {
  finished({ "GET /link": () => ({ enabled: true, identity: false, wordsKept: false }) })
  await until(() => byText("p", /This server has no popcan.app ID/), "no ID")
  app?.unmount()
  stop?.()
  finished({ "GET /link": () => ({ enabled: false, identity: false, wordsKept: false }) })
  await heading(/Alex$/)
  await until(() => byText("h2", "When you like"), "the list")
  expect(byText("h2", "Your popcan.app ID")).toBeUndefined()
})

test("where statistics are off the setup speaks of news alone", async () => {
  const p = popcan({ "GET /stats": () => ({ on: false, off: "server", erasing: false, firstAt: 1 }) }, true)
  open(p, "/setup?step=allow")
  await until(() => byText("p", "Popcan gets news from popcan.app."), "news")
  expect(byText("p", /numbers about its use/)).toBeUndefined()
})
