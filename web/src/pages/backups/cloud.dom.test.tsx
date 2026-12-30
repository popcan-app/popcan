import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import { backupPlace, backupsServer, type BackupState } from "../../testing/backups"
import { button, byText, click, goTo, mount, press, until, type, type Mounted } from "../../testing/dom"
import { main, server } from "../../testing/machines"
import { setNarrow } from "../../testing/page"
import { Refusal, serve, type Route } from "../../testing/server"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { StatusProvider } = await import("../../shell/status")
const { FailureLine } = await import("../../shell/failures")
const { t } = await import("../../i18n")
const { default: Backups } = await import("./index")
const { PlaceForm } = await import("./places")
const { pageOf } = await import("./cloud")

const realMedia = window.matchMedia
let app: Mounted | undefined
let net: ReturnType<typeof serve>
/** The same request twice within half a second is sent once. */
const another = () => new Promise((done) => setTimeout(done, 520))
/** A sign-in is looked at every second and a half. */
const waits = { timeout: 20_000 }

beforeEach(() => goTo("/backups"))
afterEach(async () => {
  app?.unmount()
  net.stop()
  await another()
  window.matchMedia = realMedia
})

function open(over: Partial<BackupState> = {}, more: Record<string, Route> = {}) {
  const b = backupsServer({ clouds: { items: ["google", "dropbox"], own: true }, ...over })
  net = serve({
    ...b.routes,
    "GET /backups-status": () => ({ devicesReady: false, phoneBytes: 0, phoneCount: 0, running: false }),
    "GET /system/restart": () => ({ possible: true, started: 5, stopped: [] }),
    "GET /settings": () => [],
    ...more,
  })
  app = mount(
    <StatusProvider>
      <Backups />
      <FailureLine />
    </StatusProvider>,
  )
  return b
}

const text = () => document.body.textContent ?? ""
const shows = (what: string) => until(() => text().includes(what), what)
const inDialog = (name: string) =>
  until(() => byText("[role=dialog] button:not(:disabled), [role=alertdialog] button", name), name)
const row = async (label: string) => click(await until(() => byText("li button", new RegExp(`^${label}`)), label))
const closed = () => until(() => !document.querySelector("[role=dialog]"), "the page")
const names = () => [...document.querySelectorAll("[role=dialog] li button")].map((x) => x.textContent ?? "")
const drive = (over: Parameters<typeof backupPlace>[0] = {}) =>
  backupPlace({ id: "gd", kind: "google", name: "Drive", account: "alex@example.com", ...over })

async function choose(label: string) {
  await click(await button(t("backups.places.add")))
  await row(label)
}
const signIn = async (cloud: string) => click(await inDialog(t("backups.cloud.signIn", { cloud })))

for (const small of [false, true])
  test(`what people have stands first and the rest under More, ${small ? "narrow" : "wide"}`, async () => {
    if (small) setNarrow(true)
    open()
    await click(await button(t("backups.places.add")))
    await shows(t("backups.places.google"))
    const first = ["google", "dropbox", "webdav", "disk"] as const
    expect(names().map((n, i) => n.startsWith(t(`backups.places.${first[i]!}`)))).toEqual([true, true, true, true])
    const more = await until(() => byText("[aria-expanded]", /^More/), "More")
    more.focus()
    await press("Enter")
    expect(more.getAttribute("aria-expanded")).toBe("true")
    const rest = ["sftp", "s3", "onedrive"] as const
    expect(
      names()
        .slice(4)
        .map((n, i) => n.startsWith(t(`backups.places.${rest[i]!}`))),
    ).toEqual([true, true, true])
    expect(document.querySelector("[role=dialog] img")).toBeNull()
  })

test("a cloud Popcan is not registered at is not shown", async () => {
  open({ clouds: { items: [], own: false } })
  await click(await button(t("backups.places.add")))
  await shows(t("backups.places.webdav"))
  await click(await until(() => byText("[aria-expanded]", /^More/), "More"))
  expect(text()).not.toContain(t("backups.places.google"))
  expect(text()).not.toContain(t("backups.places.onedrive"))
})

test(
  "Google Drive: a code, its page, and the panel goes on by itself",
  async () => {
    const b = open({ phone: { bytes: 1 } })
    await choose(t("backups.places.google"))
    await shows(t("backups.cloud.rights"))
    await shows(t("backups.cloud.sealed", { cloud: "Google" }))
    await signIn("Google")
    await shows("ABCD-EFGH")
    await shows(t("backups.cloud.check", { host: "www.google.com/device", cloud: "Google" }))
    const link = byText("[role=dialog] a", t("backups.cloud.open", { cloud: "Google" }))
    expect(link?.getAttribute("href")).toBe("https://www.google.com/device")
    expect(link?.getAttribute("rel")).toContain("noopener")
    await until(() => byText("[role=status]", new RegExp(t("backups.cloud.waiting"))), "waiting is announced")
    b.state.signIn = { ...b.state.signIn!, state: "ready", account: "alex@example.com" }
    await shows(t("backups.cloud.ready", { account: "alex@example.com" }))
    await click(await inDialog(t("common.action.add")))
    await closed()
    expect(net.sent("POST", "/backups-places")).toEqual([
      { kind: "google", name: "Google Drive", signIn: expect.stringMatching(/^si_/), phone: true },
    ])
    expect(b.state.plan.places).toHaveLength(2)
  },
  waits,
)

test("Dropbox: the code of its page is pasted, and a wrong one is told", async () => {
  const b = open()
  await choose(t("backups.places.dropbox"))
  await signIn("Dropbox")
  await type("[name=code]", "bad")
  await click(await inDialog(t("auth.action.continue")))
  await shows(t("backups.cloud.pasteWrong"))
  await type("[name=code]", "good")
  document.querySelector<HTMLElement>("[name=code]")!.focus()
  await press("Enter")
  await shows(t("backups.cloud.ready", { account: "alex@example.com" }))
  await type("[name=name]", "Box")
  await click(await inDialog(t("common.action.add")))
  await until(() => b.state.places.some((p) => p.name === "Box"), "the place")
})

for (const [state, says] of [
  ["denied", "backups.cloud.denied"],
  ["expired", "backups.cloud.expired"],
  ["failed", "backups.trouble.away"],
] as const)
  test(
    `a sign-in that ends without an account says why and begins again: ${state}`,
    async () => {
      const b = open()
      await choose(t("backups.places.google"))
      await signIn("Google")
      await shows("ABCD-EFGH")
      b.state.signIn = { ...b.state.signIn!, state, ...(state === "failed" ? { error: "away" as const } : {}) }
      await until(() => byText("[role=alert]", new RegExp(t(says))), says)
      await click(await inDialog(t("backups.cloud.begin")))
      await shows("ABCD-EFGH")
    },
    waits,
  )

test(
  "a sign-in the server forgot counts as too long",
  async () => {
    const b = open()
    await choose(t("backups.places.google"))
    await signIn("Google")
    await shows("ABCD-EFGH")
    delete b.state.signIn
    await shows(t("backups.cloud.expired"))
  },
  waits,
)

test("going back ends the sign-in at the server too", async () => {
  const b = open()
  await choose(t("backups.places.google"))
  await signIn("Google")
  await shows("ABCD-EFGH")
  await click(await inDialog(t("common.action.back")))
  await until(() => b.state.signIn === undefined, "no sign-in")
  await inDialog(t("backups.cloud.signIn", { cloud: "Google" }))
})

test("a full account is told as one, and the sign-in can be used again", async () => {
  const b = open({ fails: { step: "write", error: "no-space" } })
  await choose(t("backups.places.dropbox"))
  await signIn("Dropbox")
  await type("[name=code]", "good")
  await click(await inDialog(t("auth.action.continue")))
  await click(await inDialog(t("common.action.add")))
  await shows(t("backups.cloud.full", { cloud: "Dropbox" }))
  delete b.state.fails
  await another()
  await click(await inDialog(t("common.action.add")))
  await closed()
})

test("a registration of the owner's own goes along, and a wrong one is marked", async () => {
  let refuse = true
  const b = backupsServer()
  open(
    {},
    {
      "POST /backups-places-sign-in": (body, a) =>
        refuse
          ? new Refusal(422, { errors: [{ location: "body.client", message: "no" }] })
          : b.routes["POST /backups-places-sign-in"]!(body, a),
    },
  )
  await choose(t("backups.places.google"))
  await click(await until(() => document.querySelector("[role=dialog] [role=checkbox]"), "own"))
  await shows(t("backups.cloud.ownGoogle"))
  expect(text()).not.toContain(t("backups.cloud.rights"))
  await type("[name=client]", "mine")
  await type("[name=clientSecret]", "sample")
  await signIn("Google")
  await until(() => document.querySelector("[name=client][aria-invalid=true]"), "the mark")
  refuse = false
  await signIn("Google")
  await shows("ABCD-EFGH")
  expect(net.sent("POST", "/backups-places-sign-in").at(-1)).toEqual({
    cloud: "google",
    client: "mine",
    clientSecret: "sample",
  })
})

test(
  "a place that was signed out is signed in again, and only with the same account",
  async () => {
    const b = open({ places: [backupPlace(), drive({ error: "signed-out", since: 1 })] })
    await row("Drive")
    await click(await inDialog(t("backups.cloud.again")))
    await signIn("Google")
    await shows("ABCD-EFGH")
    expect(net.sent("POST", "/backups-places-sign-in")).toEqual([{ cloud: "google", place: "gd" }])
    b.state.signIn = { ...b.state.signIn!, state: "ready", account: "other@example.com" }
    await shows(t("backups.cloud.another", { account: "alex@example.com" }))
    await click(await inDialog(t("backups.cloud.begin")))
    await shows("ABCD-EFGH")
    b.state.signIn = { ...b.state.signIn, state: "ready", account: "alex@example.com" }
    await closed()
    expect(b.state.places[1]?.error).toBeUndefined()
  },
  waits,
)

test("a cloud says whose it is and how much is free, and is renamed without a sign-in", async () => {
  const b = open({ places: [backupPlace(), drive({ client: "mine", room: { total: 15e9, used: 5e9 } })] })
  await row("Drive")
  await shows("alex@example.com")
  await shows(t("backups.cloud.ownGoogle"))
  await until(() => /free/.test(document.querySelector("[role=dialog]")?.textContent ?? ""), "room")
  await click(await inDialog(t("backups.places.change")))
  await type("[role=dialog] [name=name]", "Cloud")
  await click(await inDialog(t("common.action.save")))
  await closed()
  expect(net.sent("PUT", "/backups-places/gd")).toEqual([{ kind: "google", name: "Cloud" }])
  expect(b.state.places[1]?.name).toBe("Cloud")
})

test("removing a place at OneDrive says where its right ends", async () => {
  open({ places: [backupPlace(), drive({ kind: "onedrive" })] })
  await row("Drive")
  await click(await inDialog(t("backups.places.remove")))
  await shows(t("backups.cloud.revoke", { cloud: "Microsoft" }))
})

test("Nextcloud: what its password opens is said first", async () => {
  open()
  await choose(t("backups.places.webdav"))
  await shows(t("backups.webdav.rights"))
  await shows(t("backups.webdav.passwordHint"))
  expect(text()).not.toContain(t("backups.cloud.rights"))
  for (const [name, value] of Object.entries({
    name: "Home",
    address: "cloud.example.com",
    user: "alex",
    password: "sample",
  }))
    await type(`[role=dialog] [name=${name}]`, value)
  await click(await inDialog(t("common.action.add")))
  await closed()
  expect(net.sent("POST", "/backups-places")).toEqual([
    { kind: "webdav", name: "Home", folder: "", address: "cloud.example.com", user: "alex", password: "sample" },
  ])
})

test("another server is offered only where one can keep backups, with what it does not protect from", async () => {
  open()
  await click(await button(t("backups.places.add")))
  await shows(t("backups.places.webdav"))
  expect(text()).not.toContain(t("backups.places.machine"))
  app?.unmount()
  let saved = false
  const machines = [
    { id: "m_a", name: "Attic" },
    { id: "m_b", name: "Cellar" },
  ]
  app = mount(<PlaceForm machines={machines} onSaved={() => (saved = true)} onClose={() => undefined} />)
  await row(t("backups.places.machine"))
  await shows(t("backups.machine.limits"))
  await click(await until(() => document.querySelector("[role=radio][value=m_b]"), "Cellar"))
  await type("[role=dialog] [name=name]", "Cellar")
  await click(await inDialog(t("common.action.add")))
  await until(() => saved, "saved")
  expect(net.sent("POST", "/backups-places")).toEqual([{ kind: "machine", name: "Cellar", machine: "m_b" }])
})

test("the page offers the other servers that work", async () => {
  open(
    {},
    {
      "GET /settings": () => [{ key: "machines.enabled", value: "true", kind: "bool", group: "x", isSet: true }],
      "GET /machines": () => [main(), server(), server({ id: "m_shed", name: "Shed", state: "away" })],
    },
  )
  await choose(t("backups.places.machine"))
  await until(() => document.querySelector("[role=dialog] [name=name]"), "the form")
  expect(text()).toContain("Attic")
  expect(text()).not.toContain("Shed")
})

test("only a page with https is opened", () => {
  expect(pageOf("https://www.google.com/device")).toBe("www.google.com/device")
  expect(pageOf("https://www.dropbox.com/oauth2/authorize?client_id=x")).toBe("www.dropbox.com/oauth2/authorize")
  expect(pageOf("javascript:alert(1)")).toBeUndefined()
  expect(pageOf("http://example.com")).toBeUndefined()
  expect(pageOf("")).toBeUndefined()
})
