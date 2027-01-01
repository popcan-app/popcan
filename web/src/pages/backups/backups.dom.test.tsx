import { afterEach, beforeEach, expect, mock, test } from "bun:test"
import type { ReactNode } from "react"
import type { Trouble } from "./words"
import { bytes } from "../../lib/format"
import { backupPlace, backupsServer, NOW, ownBackup, type BackupState } from "../../testing/backups"
import { BIG, blank, COPIES, disk, diskServer, disksOf, mainDisk, restingDisk } from "../../testing/disks"
import { taking } from "../../testing/main-move"
import { copy, serverApp } from "../../testing/server-apps"
import { button as named, byText, click, goTo, mount, press, until, type, type Mounted } from "../../testing/dom"
import { Refusal, serve, type Route } from "../../testing/server"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { StatusProvider } = await import("../../shell/status")
const { FailureLine } = await import("../../shell/failures")
const { t } = await import("../../i18n")
const { default: Backups } = await import("./index")
const { NeedsYou } = await import("../requests/home-needs")

const realMedia = window.matchMedia
let app: Mounted | undefined
let net: ReturnType<typeof serve> | undefined
let restart: { possible: boolean; started: number; stopped: [] }

const phone = {
  devicesReady: true,
  phoneCopy: NOW - 90_000,
  phoneBytes: 1,
  phoneCount: 1,
  free: 10 * 1024 ** 3,
}
const settings = { "backups.beforeUpdates": "true" }

beforeEach(() => {
  localStorage.clear()
  restart = { possible: true, started: 5, stopped: [] }
  goTo("/backups")
})

afterEach(() => {
  app?.unmount()
  app = undefined
  net?.stop()
  net = undefined
  window.matchMedia = realMedia
})

const nas = (over: Parameters<typeof backupPlace>[0] = {}) =>
  backupPlace({
    id: "nas",
    kind: "sftp",
    name: "Hallway",
    host: "nas.example",
    port: 22,
    user: "popcan",
    hostKey: "ssh-ed25519 AAAAold",
    fingerprint: "SHA256:old",
    ...over,
  })
const twoPlaces = (over: Parameters<typeof backupPlace>[0] = {}) => ({
  places: [backupPlace(), nas(over)],
  plan: { ...backupsServer().state.plan, places: ["here", "nas"] },
})

function open(over: Partial<BackupState> = {}, more: Record<string, Route> = {}, node: ReactNode = <Backups />) {
  const b = backupsServer(over)
  net = serve({
    ...b.routes,
    "GET /backups-status": () => phone,
    "GET /system/restart": () => restart,
    "GET /settings": () =>
      Object.entries(settings).map(([key, value]) => ({ key, value, kind: "string", group: "x", isSet: true })),
    "PUT /settings/*": () => ({}),
    "GET /disks": () => disksOf(diskServer()),
    ...more,
  })
  app = mount(
    <StatusProvider>
      {node}
      <FailureLine />
    </StatusProvider>,
  )
  return b
}

const theList = <Backups match={{ params: { thing: "popcan" }, query: new URLSearchParams() }} />

function narrow() {
  window.matchMedia = ((query: string) => ({
    matches: query.includes("47.99rem"),
    media: query,
    addEventListener: () => {},
    removeEventListener: () => {},
  })) as unknown as typeof window.matchMedia
}

const text = () => document.body.textContent ?? ""
const shows = (what: string) => until(() => text().includes(what), what)
const gone = (what: string) => until(() => !text().includes(what), `no ${what}`)
const dialog = () => until(() => document.querySelector("[role=dialog], [role=alertdialog]"), "the dialog")
const inDialog = (name: string) =>
  until(
    () =>
      [...document.querySelectorAll<HTMLElement>("[role=dialog] button, [role=alertdialog] button")].findLast(
        (b) => b.textContent?.trim() === name && !b.hasAttribute("disabled"),
      ),
    `the button ${name}`,
  )
const row = (label: string) =>
  until(() => byText("li button, li a", new RegExp(`^${label}`)), `the row ${label}`).then((r) => click(r))
const sent = (method: string, path: string) =>
  until(() => {
    const all = net?.sent(method, path) ?? []
    return all.length > 0 && { body: all.at(-1) }
  }, `${method} ${path}`).then((x) => x.body)

const openMore = async () => click(await until(() => byText("[aria-expanded=false]", /^More/), "More"))

async function menu(label: string, entry: string) {
  const trigger = await until(
    () => document.querySelector<HTMLElement>(`[aria-label^="${label}"]:not(:disabled)`),
    `the menu ${label}`,
  )
  trigger.focus()
  await press("Enter")
  await click(await until(() => byText("[role=menuitem]", entry), entry))
}

test("a backup says where it is still on its way to, until it is there", async () => {
  const places = [
    { place: "here", state: "done" as const },
    { place: "nas", state: "waiting" as const },
  ]
  open({ ...twoPlaces(), items: [ownBackup({ places })] })
  await shows("On its way to Hallway")
  app?.unmount()
  open({ ...twoPlaces(), items: [ownBackup({ places })] }, {}, theList)
  await shows("On its way to Hallway")
})

for (const small of [false, true])
  test(`everything about the backups stands on one page, ${small ? "narrow" : "wide"}`, async () => {
    if (small) narrow()
    open({ ...twoPlaces(), items: [ownBackup({ places: ["here", "nas"].map((place) => ({ place, state: "done" })) })] })
    await shows(t("backups.things.title"))
    await shows(t("backups.spot.in", { count: 2 }))
    await shows(t("backups.phone.line"))
    await shows("Hallway")
    await shows(t("backups.key.saved"))
    await shows("Light, every day at 18:00")
    await shows(t("backups.check.never"))
    expect(byText("a", /^Popcan/)?.getAttribute("href")).toBe("/backups/popcan")
    expect(byText("a", /^The phone/)?.getAttribute("href")).toBe("/phone/copies")
    expect(text()).not.toMatch(/restic|snapshot|\barea/i)
  })

const heroes: [string, Partial<BackupState>, string, string?][] = [
  ["no backup yet", { items: [] }, "backups.empty.title"],
  ["the first waits for the phone", { items: [], status: { first: "phone" } }, "backups.hero.empty.phone"],
  ["the first waits for the key", { items: [], status: { first: "key" } }, "backups.hero.empty.key"],
  ["the first comes now", { items: [], status: { first: "now" } }, "backups.hero.empty.now"],
  ["one disk", {}, "backups.places.oneDisk", "backups.places.add"],
  ["the key is not saved", { key: { id: "k1", saved: false, broken: false } }, "backups.hero.unsavedText"],
  ["the key is gone", { key: { saved: false, broken: true } }, "backups.blocked.key", "backups.own.key.putBack"],
  ["the engine does not start", { status: { blocked: "engine" } }, "backups.blocked.engine", "backups.hero.server"],
  ["the list of places is damaged", { placesBroken: true }, "backups.blocked.places", "backups.page.backUpNow"],
  ["no place is left", { status: { blocked: "places" }, placesBroken: true }, "backups.trouble.places"],
  [
    "no room",
    { items: [ownBackup({ status: "failed", error: "no-space" })] },
    "backups.trouble.noSpace",
    "backups.hero.makeRoom",
  ],
  ["another key of a host", twoPlaces({ error: "host-key" }), "backups.trouble.hostKey", "backups.hero.look"],
  [
    "a restore that did not start",
    { status: { lastRestore: { id: "bk_1", needsRestart: false, error: "newer", finished: NOW } } },
    "backups.trouble.newer",
    "common.action.close",
  ],
]
for (const [name, state, says, does] of heroes)
  test(`the page says what is wrong and what to do: ${name}`, async () => {
    open(state)
    await shows(t(says as "backups.empty.title"))
    if (does) await named(t(does as "backups.empty.title"))
  })

test("files that could not be read are counted", async () => {
  open({ items: [ownBackup({ unread: 3 })] })
  await shows(t("backups.own.unread", { count: 3 }))
})

test("a place that is away is named with the time and where new backups go", async () => {
  open(twoPlaces({ error: "away", since: NOW - 9000 }))
  await shows(t("backups.hero.placeAway", { place: "Hallway" }))
  await shows("New backups stay on this server until it is back.")
  await click(await named(t("backups.hero.look")))
  await click(await inDialog(t("backups.places.test")))
  await shows(t("backups.places.passed"))
})

test("a backup is made in the background and stands in the list when it is done", async () => {
  const b = open({ items: [] })
  await click(await named(t("backups.page.backUpNow")))
  await shows(t("backups.hero.running"))
  expect(b.state.items).toHaveLength(1)
  b.finish()
  await gone(t("backups.hero.running"))
  await shows(t("backups.places.oneDisk"))
})

test("a backup waits for that of something else, but not for another of Popcan", async () => {
  const waiting = ownBackup({ id: "bk_9", trigger: "manual", status: "running", created: NOW })
  const b = open(
    { status: { work: { kind: "backup", thing: "phone" } } },
    {
      "POST /backups-own": () => {
        b.state.items = [waiting, ...b.state.items]
        return waiting
      },
    },
  )
  await shows(t("backups.hero.running"))
  // The hero is drawn anew once after it loads, and a click on the old button is lost.
  await until(() => {
    if (net!.sent("POST", "/backups-own").length > 0) return true
    byText("button:not(:disabled)", t("backups.page.backUpNow"))?.click()
    return false
  }, "the wish")
  await until(() => !byText("button", t("backups.page.backUpNow")), "no button")
  await shows(t("backups.hero.running"))
})

test("a busy server is told in plain words", async () => {
  open(
    { plan: { ...backupsServer().state.plan, preset: "off" } },
    { "PUT /backups-plan": () => new Refusal(409, { code: "busy" }) },
  )
  await click(await named(t("backups.hero.turnOn")))
  await shows(t("backups.work.busy"))
})

test("a restore needs no key, waits for the restart and says what it did", async () => {
  const places = ["here", "nas"].map((place) => ({ place, state: "done" as const }))
  const b = open(
    {
      ...twoPlaces(),
      items: [
        ownBackup({
          places,
          contents: [{ kind: "app", owner: "skill:shop", path: "a", files: 0, bytes: 0, missing: "phone-off" }],
        }),
      ],
    },
    {},
    theList,
  )
  await click(
    await until(
      () => document.querySelector(`[aria-label^="${t("backups.list.restoreOf", { when: "" }).trim()}"]`),
      "restore",
    ),
  )
  await shows(t("backups.restore.missing", { count: 1 }))
  await shows(t("backups.restoring.fromNearest"))
  expect((await dialog()).querySelector("textarea, input")).toBeNull()
  await click(await inDialog(t("backups.restore.confirm")))
  expect(await sent("POST", "/backups-own/items/bk_1/restore")).toEqual({})
  await until(() => location.pathname === "/backups", "the page")
  app?.unmount()
  app = mount(
    <StatusProvider>
      <Backups />
    </StatusProvider>,
  )
  await shows(t("backups.restoring.copy"))
  b.finish()
  await shows(t("backups.hero.ready"))
  app.unmount()
  delete b.state.status.pendingRestore
  restart = { ...restart, started: 6 }
  app = mount(
    <StatusProvider>
      <Backups />
    </StatusProvider>,
  )
  await shows(t("backups.hero.restoredWeek"))
  expect(text()).not.toContain(t("backups.hero.restoredCopy"))
  app.unmount()
  b.state.status.lastRestore = { id: "bk_1", needsRestart: false, copy: "bk_2", readableUntil: NOW + 3600 }
  app = mount(
    <StatusProvider>
      <Backups />
    </StatusProvider>,
  )
  await shows(t("backups.hero.restoredCopy"))
  await shows("The database and the Stash key from before the restore stay on this server until ")
  await click(await named(t("common.action.done")))
  await gone(t("backups.hero.restoredWeek"))
})

test("a server that cannot restart itself gives the command, and the restore can be given up", async () => {
  restart = { ...restart, possible: false }
  open({ status: { pendingRestore: "bk_1" } })
  await shows("podman restart popcan")
  await click(await named(t("backups.restore.cancel")))
  await gone(t("backups.hero.readyByHand"))
})

test("a restart that needs a new sign-in is followed all the same", async () => {
  let known = false
  open(
    { status: { pendingRestore: "bk_1" } },
    {
      "POST /system/restart": () => (known ? {} : new Refusal(428)),
      "POST /session/password": () => {
        known = true
        return {}
      },
    },
  )
  await click(await named(t("backups.hero.restart")))
  await click(await inDialog(t("backups.restart.do")))
  await shows(t("auth.confirm.title"))
  document.querySelector("[role=dialog] form")!.dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }))
  await shows(t("backups.hero.restarting"))
})

test("the list says where a backup is, keeps one for good and asks before it deletes", async () => {
  const b = open(
    {
      ...twoPlaces(),
      items: [
        ownBackup({
          places: [
            { place: "here", state: "done" },
            { place: "nas", state: "failed", error: "no-space" },
          ],
        }),
        ownBackup({ id: "bk_0", status: "failed", error: "interrupted", created: NOW - 200_000 }),
      ],
    },
    {},
    theList,
  )
  await shows(t("backups.trouble.interrupted"))
  const more = t("backups.list.moreOf", { when: "" }).trim()
  await menu(more, t("backups.list.what"))
  await shows(t("backups.spot.failed"))
  await shows(t("backups.trouble.noSpace"))
  await press("Escape")
  await until(() => !document.querySelector("[role=dialog]"), "the list")
  await menu(more, t("backups.list.keep"))
  await shows(t("backups.list.kept"))
  await menu(more, t("backups.list.unkeep"))
  await until(() => b.state.items[0]?.pinned === false, "not kept")
  await until(() => !text().includes(t("backups.list.kept")), "not kept")
  await menu(more, t("common.action.delete"))
  await shows(t("backups.own.deleteText"))
  await click(await inDialog(t("common.action.delete")))
  await shows(t("backups.own.deletingHint"))
  b.finish()
  await gone(t("backups.own.deletingHint"))
})

test("a disk is chosen from those of the server and brings its name", async () => {
  const b = open(
    {},
    {
      "GET /disks": () =>
        disksOf(
          diskServer({ machine: "m", name: "Attic", main: false, disks: [disk({ id: "far", name: "Far" })] }),
          diskServer({ disks: [mainDisk(), disk(), disk({ id: "x", name: "Full one", low: "stops" }), restingDisk()] }),
        ),
    },
  )
  await click(await named(t("backups.places.add")))
  await row(t("backups.places.disk"))
  await shows(t("backups.disk.away"))
  const radios = [...(await dialog()).querySelectorAll<HTMLElement>("[role=radio]")]
  expect(radios.map((r) => [r.getAttribute("value"), r.hasAttribute("disabled")])).toEqual([
    [BIG, false],
    ["x", true],
    [COPIES, true],
  ])
  await shows(t("backups.disk.house"))
  await click(await inDialog(t("common.action.add")))
  expect(await sent("POST", "/backups-places")).toEqual({ kind: "disk", name: "Big", disk: BIG })
  await until(() => b.state.places.length === 2, "the place")
})

test("the page of a new disk leads straight to it as a place", async () => {
  const other = disk({ id: COPIES, name: "Copies" })
  open(
    {},
    { "GET /disks": () => disksOf(diskServer({ disks: [mainDisk(), disk({ usedFor: "backups" }), other] })) },
    <Backups match={{ params: {}, query: new URLSearchParams({ disk: COPIES }) }} />,
  )
  await until(() => document.querySelector(`[role=radio][value="${COPIES}"][aria-checked=true]`), "the disk")
  await click(await inDialog(t("common.action.add")))
  expect(await sent("POST", "/backups-places")).toEqual({ kind: "disk", name: "Copies", disk: COPIES })
  await until(() => !document.querySelector("[role=dialog]"), "the page")
})

for (const [what, server, words, go, to] of [
  ["no second disk", { disks: [mainDisk()] }, "backups.disk.none", "backups.disk.open", "/settings/system/disks"],
  [
    "a new one",
    { disks: [mainDisk()], new: [blank()] },
    "backups.disk.fresh",
    "disks.new.see",
    `/settings/system/drive/${"d".repeat(64)}`,
  ],
  [
    "disks nobody can see",
    { disks: [], state: "unknown" },
    "backups.disk.unseen",
    "backups.disk.open",
    "/settings/system/disks",
  ],
] as const)
  test(`without a disk for backups the form says what comes first: ${what}`, async () => {
    open(
      {},
      {
        "GET /disks": () =>
          disksOf(diskServer({ ...server, disks: [...server.disks], new: "new" in server ? [...server.new] : [] })),
      },
    )
    await click(await named(t("backups.places.add")))
    await row(t("backups.places.disk"))
    await shows(t(words))
    const add = byText("[role=dialog] button", t("common.action.add"))
    expect(add?.hasAttribute("disabled")).toBe(true)
    await click(await inDialog(t(go)))
    expect(location.pathname).toBe(to)
  })

test("a disk that is a place already keeps its choice while it is not connected", async () => {
  const at = backupPlace({ id: "usb", kind: "disk", name: "USB", disk: COPIES, error: "away" })
  open(
    { places: [backupPlace(), at] },
    { "GET /disks": () => disksOf(diskServer({ disks: [mainDisk(), disk(), restingDisk()] })) },
  )
  await row("USB")
  await shows(t("backups.disk.away"))
  expect((await dialog()).querySelector(`a[href="/settings/system/disk/${COPIES}"]`)).not.toBeNull()
  await click(await inDialog(t("backups.places.change")))
  await type("[role=dialog] input[name=name]", "USB disk")
  await click(await inDialog(t("common.action.save")))
  expect(await sent("PUT", "/backups-places/usb")).toEqual({ kind: "disk", name: "USB disk", disk: COPIES })
})

test("a place whose disk was forgotten does not move to another disk by itself", async () => {
  const at = backupPlace({ id: "usb", kind: "disk", name: "USB", disk: COPIES, error: "away" })
  open({ places: [backupPlace(), at] }, { "GET /disks": () => disksOf(diskServer({ disks: [mainDisk(), disk()] })) })
  await row("USB")
  await click(await inDialog(t("backups.places.change")))
  await shows("Big")
  expect(byText("button", t("common.action.save"))?.hasAttribute("disabled")).toBe(true)
})

test("a NAS shows its key and Popcan's line before anything is saved", async () => {
  open()
  await click(await named(t("backups.places.add")))
  await openMore()
  await row(t("backups.places.sftp"))
  await type("[role=dialog] input[name=name]", "Hallway")
  await type("[role=dialog] input[name=host]", "nas.example")
  await type("[role=dialog] input[name=user]", "popcan")
  await click((await dialog()).querySelector("[role=radio][value=key]")!)
  await click(await inDialog(t("backups.places.look")))
  await shows("SHA256:host")
  await shows("ssh-ed25519 AAAApopcan popcan")
  expect(net?.sent("POST", "/backups-places-look")).toEqual([{ host: "nas.example", port: 22 }])
  expect(net?.sent("POST", "/backups-places")).toEqual([])
  await click(await inDialog(t("backups.places.accept")))
  expect(await sent("POST", "/backups-places")).toEqual({
    kind: "sftp",
    name: "Hallway",
    folder: "",
    host: "nas.example",
    port: 22,
    user: "popcan",
    hostKey: "ssh-ed25519 AAAAhost",
    byKey: true,
  })
  await until(() => !document.querySelector("[role=dialog]"), "the page")
})

async function typeNas(byKey: boolean) {
  await click(await named(t("backups.places.add")))
  await openMore()
  await row(t("backups.places.sftp"))
  for (const [name, value] of Object.entries({ name: "Hallway", host: "nas.example", port: "22x", user: "popcan" }))
    await type(`[role=dialog] input[name=${name}]`, value)
  if (byKey) await click((await dialog()).querySelector("[role=radio][value=key]")!)
  else await type("[role=dialog] input[name=password]", "secret")
  await click(await inDialog(t("backups.places.look")))
  await shows("SHA256:host")
}

test("Popcan's line stays in sight when the server does not know it yet", async () => {
  const b = open({ fails: { step: "reach", error: "sign-in" } })
  await typeNas(true)
  await click(await inDialog(t("backups.places.accept")))
  await shows(t("backups.trouble.signIn"))
  await shows("ssh-ed25519 AAAApopcan popcan")
  delete b.state.fails
  await type("[role=dialog] input[name=name]", "Hall")
  await click(await inDialog(t("common.action.add")))
  await until(() => b.state.places.length === 2, "the place")
})

test("a field refused after the host key was accepted is marked in the form", async () => {
  open({}, { "POST /backups-places": () => new Refusal(422, { errors: [{ location: "body.user", message: "no" }] }) })
  await typeNas(false)
  await click(await inDialog(t("backups.places.accept")))
  await shows(t("backups.places.wrong"))
  expect(document.querySelector("input[name=user]")?.getAttribute("aria-invalid")).toBe("true")
})

test("a password is kept only while the address stays the same", async () => {
  open(twoPlaces())
  await row("Hallway")
  await click(await inDialog(t("backups.places.change")))
  await shows(t("backups.places.secretKept"))
  await type("[role=dialog] input[name=user]", "other")
  await gone(t("backups.places.secretKept"))
  expect(byText("[role=dialog] button", t("common.action.save"))?.hasAttribute("disabled")).toBe(true)
})

test("a backup no place has whole is not offered, and older pages of the list are read too", async () => {
  const old = ownBackup({ id: "bk_0", created: NOW - 400_000, places: [{ place: "here", state: "damaged" }] })
  let asked = 0
  open(
    {},
    {
      "GET /backups-own": () => (++asked % 2 === 0 ? { items: [old] } : { items: [ownBackup()], next: "more" }),
    },
    theList,
  )
  await shows(t("backups.spot.damaged"))
  const restores = [...document.querySelectorAll(`[aria-label^="${t("backups.list.restoreOf", { when: "" }).trim()}"]`)]
  expect(restores.map((r) => r.hasAttribute("disabled"))).toEqual([false, true])
})

test("a host that does not answer is told in the dialog", async () => {
  open({ host: { error: "away" } })
  await click(await named(t("backups.places.add")))
  await openMore()
  await row(t("backups.places.sftp"))
  for (const [name, value] of Object.entries({
    name: "Hallway",
    host: "nas.example",
    user: "popcan",
    password: "secret",
  }))
    await type(`[role=dialog] input[name=${name}]`, value)
  await click(await inDialog(t("backups.places.look")))
  await shows(t("backups.trouble.away"))
})

test("a new place gets the phone's backups too unless the owner says no", async () => {
  const b = open({ phone: { bytes: 3_000_000_000 } })
  for (const too of [true, false]) {
    await click(await named(t("backups.places.add")))
    await row(t("backups.places.disk"))
    await type("[role=dialog] input[name=name]", "USB")
    await shows(t("backups.places.phoneSize", { size: bytes(3_000_000_000) }))
    if (!too) await click((await dialog()).querySelector("[role=checkbox]")!)
    const before = b.state.places.length
    await click(await inDialog(t("common.action.add")))
    await until(() => b.state.places.length === before + 1, "the place")
    const input = { kind: "disk", name: "USB", disk: BIG }
    expect(await sent("POST", "/backups-places")).toEqual(too ? { ...input, phone: true } : input)
    await until(() => !document.querySelector("[role=dialog]"), "the page")
  }
})

test("a place that is there is not asked about the phone", async () => {
  open({ ...twoPlaces(), phone: { bytes: 3_000_000_000 } })
  await row("Hallway")
  await click(await inDialog(t("backups.places.change")))
  await shows(t("backups.places.secretKept"))
  await gone(t("backups.places.phone"))
})

async function typeS3(address: string) {
  await click(await named(t("backups.places.add")))
  await openMore()
  await row(t("backups.places.s3"))
  for (const [name, value] of Object.entries({
    name: "Cloud",
    address,
    bucket: "popcan",
    accessKey: "AK",
    secret: "SK",
  }))
    await type(`[role=dialog] input[name=${name}]`, value)
}

const failures: [NonNullable<BackupState["fails"]>, "backups.places.step.reach", "backups.trouble.away"][] = (
  [
    ["reach", "certificate"],
    ["make", "refused"],
    ["make", "begun"],
    ["open", "key"],
    ["write", "no-space"],
    ["reach", "slow"],
  ] satisfies [string, Trouble][]
).map(([step, error]) => [{ step, error }, `backups.places.step.${step}`, error] as never)

for (const [fails, step] of failures)
  test(`a test of S3 that fails names the step and the reason: ${fails.step}, ${fails.error}`, async () => {
    const { TROUBLE } = await import("./words")
    const b = open({ fails })
    await typeS3("https://s3.example")
    await click(await inDialog(t("common.action.add")))
    await shows(t("backups.places.failed"))
    await shows(t(step))
    await shows(t(TROUBLE[fails.error!]))
    expect(b.state.places).toHaveLength(1)
    delete b.state.fails
    await type("[role=dialog] input[name=region]", "eu")
    await click(await inDialog(t("common.action.add")))
    await until(() => b.state.places.length === 2, "the place")
  })

test("a field that cannot be used is marked, and an address without https is explained", async () => {
  open({}, { "POST /backups-places": () => new Refusal(422, { errors: [{ location: "body.bucket", message: "no" }] }) })
  await typeS3("http://s3.example")
  await shows(t("backups.places.addressHttp"))
  await click(await inDialog(t("common.action.add")))
  await shows(t("backups.places.wrong"))
  expect(document.querySelector("input[name=bucket]")?.getAttribute("aria-invalid")).toBe("true")
  expect(document.querySelector("input[name=address]")?.getAttribute("aria-invalid")).not.toBe("true")
})

test("a place whose host has another key is looked at again before it is changed", async () => {
  const b = open(twoPlaces({ error: "host-key" }))
  await click(await named(t("backups.hero.look")))
  await click(await inDialog(t("backups.places.change")))
  await type("[role=dialog] input[name=password]", "secret")
  await click(await inDialog(t("backups.places.look")))
  await shows("SHA256:host")
  expect((await dialog()).textContent).toContain(t("backups.trouble.hostKey"))
  await click(await inDialog(t("backups.places.accept")))
  await until(() => b.state.places[1]?.hostKey === "ssh-ed25519 AAAAhost", "the new key")
})

test("a place says what stays in it, and is removed after a question", async () => {
  const b = open(twoPlaces({ keepsAll: true, waiting: 2 }))
  await row("Hallway")
  await shows(t("backups.places.keepsAll"))
  await shows(t("backups.places.waiting", { count: 2 }))
  await click(await inDialog(t("backups.places.remove")))
  await shows(t("backups.places.removeText"))
  await click(await inDialog(t("backups.places.remove")))
  await until(() => b.state.places.length === 1, "one place")
})

test("backups that would not come back whole are told in their place", async () => {
  open(twoPlaces({ lost: 2 }))
  await row("Hallway")
  await shows(t("backups.places.mended", { place: "Hallway" }))
})

test("the key is shown, with the one line about restic, and saved by a word of the owner", async () => {
  const b = open({ key: { id: "k1", created: NOW, saved: false, broken: false } })
  await click(await named(t("backups.key.show.label")))
  await shows("PCBK2-AAAAA-BBBBB-CCCCC-DDDDD-EEEEE-FFFFF-GGGGG")
  expect(text().match(/restic/g)).toHaveLength(1)
  await click(await inDialog(t("backups.key.show.saved")))
  await until(() => b.state.key.saved, "saved")
  expect(await sent("POST", "/backups-key/saved")).toEqual({ id: "k1" })
})

test("a saved key is compared", async () => {
  open()
  await row(t("backups.key.check.title"))
  for (const [key, answer] of [
    ["PCBK2-SHORT", "incomplete"],
    ["PCBK2-AAAAA-BBBBB-CCCCC-DDDDD-EEEEE-FFFFF-HHHHH", "none"],
    ["PCBK2-AAAAA-BBBBB-CCCCC-DDDDD-EEEEE-FFFFF-GGGGG", "current"],
  ] as const) {
    await type("[role=dialog] textarea", key)
    await click(await inDialog(t("backups.key.check.action")))
    await shows(t(`backups.own.key.${answer}`))
  }
})

test("a changed key is shown at once with the one before, and a place that is away needs both", async () => {
  const b = open(twoPlaces({ error: "away", since: NOW }))
  await row(t("backups.own.key.change"))
  await shows(t("backups.own.key.changeWarning"))
  await click(await inDialog(t("backups.own.key.change")))
  await shows("NEW2")
  await shows(t("backups.own.key.before"))
  await shows(t("backups.own.key.changing"))
  b.finish()
  await click(await inDialog(t("backups.key.show.saved")))
  await shows(t("backups.own.key.away", { place: "Hallway" }))
})

test("starting over says what is deleted, then shows the new key", async () => {
  const b = open()
  await row(t("backups.own.over.do"))
  await shows(t("backups.own.over.text"))
  await shows(t("backups.own.over.kept"))
  await click(await inDialog(t("backups.own.over.confirm")))
  await shows("NEW2")
  b.finish()
  expect(b.state.items[0]?.id).not.toBe("bk_1")
})

test("a broken key is put back, and a wrong one is refused in the dialog", async () => {
  const b = open({ key: { saved: false, broken: true } })
  await click(await named(t("backups.own.key.putBack")))
  await type("[role=dialog] textarea", "PCBK2-WRONG")
  await click(await inDialog(t("backups.own.key.putBack")))
  await shows(t("backups.own.key.putBackWrong"))
  await type("[role=dialog] textarea", b.state.keyText)
  await click(await inDialog(t("backups.own.key.putBack")))
  await gone(t("backups.blocked.key"))
})

const choose = async (value: string) => click((await dialog()).querySelector(`[role=radio][value=${value}]`)!)

test("the plan is a choice of three, with the details below", async () => {
  const b = open(twoPlaces())
  await row(t("backups.plan.title"))
  await choose("full")
  await click(await inDialog(t("common.action.save")))
  expect(await sent("PUT", "/backups-plan")).toEqual({
    preset: "full",
    schedule: "0 18 * * *",
    places: ["here", "nas"],
  })
  await until(() => !document.querySelector("[role=dialog]"), "the page")
  await shows("Full, every day at 18:00")
  await row(t("backups.plan.title"))
  await choose("own")
  for (const name of ["daily", "weekly", "monthly"]) await type(`[role=dialog] input[name=${name}]`, "0")
  await shows(t("backups.preset.nothing"))
  expect(byText("[role=dialog] button", t("common.action.save"))?.hasAttribute("disabled")).toBe(true)
  await type("[role=dialog] input[name=last]", "5")
  const boxes = (await dialog()).querySelectorAll("[role=checkbox]")
  await click(boxes[1]!)
  await click(await inDialog(t("common.action.save")))
  await until(() => b.state.plan.preset === "own", "own rules")
  expect(b.state.plan.rules.keep).toEqual({ last: 5, daily: 0, weekly: 0, monthly: 0 })
  expect(b.state.plan.rules).toMatchObject({ checkEvery: "week", checkParts: 8, trialEvery: "month" })
  expect(b.state.plan.places).toEqual(["here"])
  expect(net?.asked.some((a) => a.path.startsWith("/settings/"))).toBe(false)
})

test("backups that are off are turned on again with one button", async () => {
  const b = open({ plan: { ...backupsServer().state.plan, preset: "off" } })
  await shows(t("backups.hero.off"))
  await click(await named(t("backups.hero.turnOn")))
  await until(() => b.state.plan.preset === "light", "on")
  await gone(t("backups.hero.off"))
})

test("a place is read back and the newest backup tried", async () => {
  const b = open()
  await row(t("backups.check.title"))
  await shows(t("backups.check.trialNever"))
  await click(await inDialog(t("backups.check.try")))
  await shows(t("backups.work.trial", { place: t("backups.places.here") }))
  b.finish()
  await gone(t("backups.work.trial", { place: t("backups.places.here") }))
  await shows("It is good.")
  await menu(t("backups.places.moreOf", { place: t("backups.places.here") }), t("backups.check.next"))
  await until(() => b.state.status.work?.kind === "check", "the check")
  b.finish()
  await shows("Part 1 of 4 read back")
  await press("Escape")
  await shows("Read back on ")
})

test("a trial that failed says why, and far places what they download", async () => {
  open(twoPlaces({ trial: { at: NOW, backup: "bk_1", error: "damaged" }, bytes: 4 * 1024 ** 3 }))
  await row(t("backups.check.title"))
  await shows(t("backups.trouble.damaged"))
  expect(byText("li button", new RegExp(`^${t("backups.check.title")}The trial`))).toBeTruthy()
  await shows(t("backups.check.download", { size: "1.0 GB", place: "Hallway" }))
})

test("Home asks for the key until it is saved", async () => {
  const quiet = { data: undefined, error: undefined, loading: false, updated: 0, reload: () => undefined }
  const b = open(
    { key: { id: "k1", saved: false, broken: false } },
    { "GET /inbox": () => ({ items: [], counts: { needs: 0 } }) },
    <NeedsYou device={quiet} setup={quiet} />,
  )
  await click(await named(t("home.needs.key.show")))
  await shows("AAAAA")
  await click(await inDialog(t("home.needs.key.saved")))
  await until(() => b.state.key.saved, "saved")
})

test("a slow place is checked while everything else goes on", async () => {
  const b = open(twoPlaces())
  await row(t("backups.check.title"))
  await menu(t("backups.places.moreOf", { place: "Hallway" }), t("backups.check.next"))
  const line = t("backups.work.check", { place: "Hallway" })
  await shows(line)
  expect(b.state.status.work).toBeUndefined()
  const tryIt = (place: string) =>
    until(
      () => document.querySelector<HTMLButtonElement>(`[aria-label="${t("backups.check.tryOf", { place })}"]`),
      place,
    )
  expect((await tryIt("Hallway")).disabled).toBe(true)
  expect((await tryIt(t("backups.places.here"))).disabled).toBe(false)
  await press("Escape")
  await shows(line)
  expect((await named(t("backups.page.backUpNow"))).hasAttribute("disabled")).toBe(false)
  b.finish()
  await gone(line)
})

test("a restore that waits says that any other restart finishes it too", async () => {
  open({ status: { pendingRestore: "bk_1", lastRestore: { id: "bk_1", needsRestart: true, finished: NOW } } })
  await shows(t("backups.hero.anyRestart"))
})

test("Home reminds of suggested places until the owner has seen them", async () => {
  const quiet = { data: undefined, error: undefined, loading: false, updated: 0, reload: () => undefined }
  const inbox = { "GET /inbox": () => ({ items: [], counts: { needs: 0 } }) }
  const home = <NeedsYou device={quiet} setup={quiet} />
  open({ suggested: [nas()] }, inbox, home)
  await shows(t("home.needs.places.title"))
  app?.unmount()
  net?.stop()
  open({ suggested: [nas()] })
  await shows(t("backups.suggested.text"))
  app?.unmount()
  net?.stop()
  open({ suggested: [nas()], key: { id: "k1", saved: false, broken: false } }, inbox, home)
  await shows(t("home.needs.key.title"))
  await until(() => (net?.sent("GET", "/backups-places").length ?? 0) > 0, "the places")
  expect(text()).not.toContain(t("home.needs.places.title"))
})

const several = (value: string) => ({
  "GET /inbox": () => ({ items: [], counts: { needs: 0 } }),
  "GET /settings": () => [{ key: "machines.enabled", value, kind: "bool", group: "x", isSet: true }],
  "GET /main-server/taking": () => taking(),
})

test("Home of a Popcan made from a backup asks about the other servers, and asks nothing while they are off", async () => {
  const quiet = { data: undefined, error: undefined, loading: false, updated: 0, reload: () => undefined }
  const home = <NeedsYou device={quiet} setup={quiet} />
  open({}, several("true"), home)
  await shows(t("machines.take.ask.title"))
  app?.unmount()
  net?.stop()
  open({ key: { id: "k1", saved: false, broken: false } }, several("false"), home)
  await shows(t("home.needs.key.title"))
  await until(() => (net?.sent("GET", "/settings").length ?? 0) > 0, "the settings")
  expect(net?.sent("GET", "/main-server/taking")).toEqual([])
  expect(text()).not.toContain(t("machines.take.ask.title"))
})

const appRow = (id: string) => document.querySelector(`a[href="/apps/server/app/${id}/copies"]`)

test("apps on the server stand among what is backed up, with their last copy and a way to all of them", async () => {
  const on = [{ key: "serverapps.enabled", value: "true", kind: "bool", group: "x", isSet: true }]
  const apps = [
    serverApp(),
    serverApp({ id: "wiki", title: "Wiki" }),
    serverApp({ id: "old", title: "Old", state: "removed" }),
  ]
  const plan = { preset: "light", places: [] }
  open(
    {},
    {
      "GET /settings": () => on,
      "GET /server-apps": () => apps,
      "GET /server-apps/notes/copies": () => ({ copies: [copy({ created: NOW - 90_000 })], plan }),
      "GET /server-apps/wiki/copies": () => ({ copies: [copy({ status: "failed" })], plan }),
    },
  )
  await until(() => appRow("notes")?.textContent?.includes("Last one"), "the last copy")
  await until(() => appRow("wiki")?.textContent?.includes(t("backups.phone.failed")), "the copy that failed")
  expect(appRow("old")).toBeNull()
})

test("recordings of calls go into the backups only when the owner turns them on", async () => {
  const b = open({ status: { soundBytes: 5_000_000 } })
  await row(t("backups.plan.title"))
  await shows(t("backups.sound.hint", { size: bytes(5_000_000) }))
  await click(await inDialog(t("common.action.save")))
  expect(await sent("PUT", "/backups-plan")).not.toHaveProperty("sound")
  await gone(t("backups.sound.title"))
  await row(t("backups.plan.title"))
  await click(
    await until(() => document.querySelector(`[role=switch][aria-label="${t("backups.sound.title")}"]`), "sw"),
  )
  await click(await inDialog(t("common.action.save")))
  await until(() => b.state.plan.sound, "recordings")
  await until(() => !document.querySelector("[role=dialog]"), "the page")
  await row(t("backups.contents.title"))
  await shows(t("backups.sound.held"))
  expect(text()).not.toContain(t("backups.contents.noSoundText"))
})

test("one line says that everything is backed up, or what is late", async () => {
  const oldest = NOW - 20 * 3600
  open({ status: { copied: { things: 9, copied: 9, oldest, late: [] } } })
  await shows("All 9 things are backed up, the oldest ")
  app?.unmount()
  net?.stop()
  const late = [
    { thing: "popcan" as const, last: oldest },
    { thing: "app" as const, name: "Immich" },
    { thing: "shared" as const },
  ]
  open({ status: { copied: { things: 9, copied: 7, oldest, late } } })
  const names = [t("backups.things.popcan"), "Immich", t("serverapps.shared.title")].join(", ")
  await shows(t("backups.copied.late", { names }))
  await shows("7 of 9 things are backed up, the oldest ")
  expect(text()).not.toContain("All 9 things")
})
