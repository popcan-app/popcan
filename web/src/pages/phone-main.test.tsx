import { expect, mock, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import type { AppPhone, AppRow, BackupStatus, OwnBackupStatus, Device, ExitView, RulesView } from "../api/api.gen"
import { StatusProvider } from "../shell/status"
import { ownBackup } from "../testing/backups"
import { PHONE_PAGES, phonePath, type PhonePart } from "./phone-view"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { Main } = await import("./phone/index")
const { AndroidPage } = await import("./phone/android")
const { CameraPage } = await import("./phone/camera")
const { setupItems } = await import("./phone/setup")

const device: Device = {
  connected: true,
  created: "2026-12-01T10:00:00Z",
  desired: "running",
  features: ["screen", "audioOut", "microphone"],
  id: "phone",
  identity: {},
  image: "ghcr.io/popcan-app/device:16",
  kind: "phone",
  name: "Phone",
  ready: true,
  resources: {} as Device["resources"],
  state: "running",
}
const phone: AppPhone = { state: "running", connected: true, off: false, usedBytes: 50, allBytes: 100 }
const shop: AppRow = {
  app: "com.example.shop",
  package: "com.example.shop",
  label: "Shop",
  user: 0,
  asks: [{ at: 1, id: "ask_1", item: "inb_1", kind: "ask", title: "Pay?" }],
  enabled: true,
  state: "ask",
  system: false,
  unread: 0,
  versionCode: 1,
  use: { display: 2, kind: "agent", chat: "c1", title: "Order the basket" },
}
const noop = () => undefined

function props(d: Partial<Device> = {}, p: Partial<AppPhone> = {}) {
  const dev = { ...device, ...d }
  return {
    device: dev,
    overview: { apps: [shop], asks: 1, at: 0, auto: true, incoming: [], phone: { ...phone, ...p }, updates: 0 },
    live: dev.state === "running" && dev.connected,
    prefs: undefined,
    prefsError: undefined,
    setPrefs: noop,
    reload: noop,
  }
}

const draw = (node: React.ReactNode) => renderToStaticMarkup(<StatusProvider>{node}</StatusProvider>)
const button = (html: string, text: string) => new RegExp(`<button(?:(?!</button>).)*${text}</button>`).exec(html)?.[0]

test("a phone that is on lists its screens and shows the owner's own one", () => {
  const html = draw(<Main {...props()} display={undefined} />)
  for (const text of ["Screens", "Your screen", "Order the basket", "Needs you", "Setup", "Large view, apps and web"])
    expect(html).toContain(text)
  expect(html).toContain('aria-label="Your screen, phone screen"')
  expect(html).not.toContain("Open task")
  expect(html).not.toContain('data-slot="screen-preview-request"><')
})

test("the address chooses the screen of a task, with its question and the way to the task", () => {
  const html = draw(<Main {...props()} display={2} />)
  expect(html).toContain('aria-label="Order the basket, phone screen"')
  expect(html).toMatch(/<a [^>]*href="\/agent\/c1"[^>]*>Open task<\/a>/)
  expect(html).not.toContain('data-slot="screen-preview-request"><')
  expect(html).toContain('href="/phone/screen?display=2"')
})

test("the shown screen keeps every way to use it", () => {
  const html = draw(<Main {...props()} display={undefined} />)
  for (const label of ["Back", "Home", "Recents", "Sound", "More"]) expect(html).toContain(`aria-label="${label}"`)
  expect(html).toContain('data-slot="stage-badge"')
})

test("a phone that is off offers to turn it on, says since when, and keeps the setup", () => {
  const html = draw(
    <Main
      {...props(
        { state: "stopped", connected: false, offSince: 1_700_000_000 },
        { state: "stopped", off: true, connected: false },
      )}
      display={2}
    />,
  )
  expect(html).toContain("Off since")
  expect(html).toContain("It stays off until you start it.")
  expect(button(html, "Turn on")).toBeDefined()
  expect(button(html, "Restart")).toBeUndefined()
  expect(html).not.toContain('data-slot="screen-preview"')
  expect(html).toContain('data-slot="setup-list"')
})

test("a phone that starts shows it on its screen", () => {
  const html = draw(
    <Main {...props({ state: "starting", connected: false }, { state: "starting" })} display={undefined} />,
  )
  expect(html).toContain("The phone is starting")
  expect(html).toContain('data-slot="screen-preview"')
  expect(button(html, "Turn on")).toBeUndefined()
})

test("Android on its way is told apart from a phone that starts, also while the phone is off", () => {
  const download = { state: "downloading", bytes: 1, since: 1, movedAt: 1 } as const
  const on = draw(
    <Main {...props({ state: "missing", connected: false, download }, { state: "missing" })} display={0} />,
  )
  expect(on).toContain("Downloading Android")
  expect(button(on, "Try again")).toBeUndefined()
  expect(on).not.toContain('role="alert"')
  const off = (d: Device["download"]) =>
    draw(
      <Main
        {...props(
          { state: "stopped", desired: "stopped", connected: false, download: d },
          { state: "stopped", off: true, connected: false },
        )}
        display={0}
      />,
    )
  expect(off(download)).toContain("ahead of the first start")
  expect(button(off(download), "Turn on")).toBeDefined()
  expect(off({ ...download, unpacking: true })).toContain("Unpacking Android")
  expect(off({ ...download, state: "failed", code: "failed" })).toContain("Popcan tries again by itself")
})

test("a newer Android comes beside a phone that runs, starts or is off", () => {
  const download = {
    state: "downloading",
    update: true,
    bytes: 5 << 20,
    total: 20 << 20,
    since: 1,
    movedAt: 1,
  } as const
  for (const page of [
    (d: Device["download"]) => draw(<Main {...props({ download: d })} display={0} />),
    (d: Device["download"]) => draw(<AndroidPage {...props({ download: d })} />),
  ]) {
    expect(page(download)).toContain("Downloading a new Android")
    expect(page(download)).toMatch(/5(\.0)? MB of 20 MB/)
    expect(page({ ...download, unpacking: true })).toContain("Unpacking Android")
    expect(page({ ...download, state: "failed", code: "failed" })).toContain("The new Android has not arrived yet")
  }
  expect(draw(<AndroidPage {...props({ download })} />)).toMatch(/<button[^>]* disabled=""(?:(?!<\/button>).)*Update/)
  const failed = draw(
    <Main {...props({ state: "failed", connected: false, gaveUp: true, download }, { state: "failed" })} display={0} />,
  )
  expect(failed).toContain('role="alert"')
  expect(button(failed, "Try again")).toBeDefined()
  const off = draw(
    <Main
      {...props(
        { state: "stopped", desired: "stopped", connected: false, download },
        { state: "stopped", off: true, connected: false },
      )}
      display={0}
    />,
  )
  expect(button(off, "Turn on")).toBeDefined()
  expect(off).not.toContain("ahead of the first start")
})

test("a phone that keeps stopping says so as an alert and can be tried again", () => {
  const html = draw(
    <Main {...props({ state: "failed", connected: false, gaveUp: true }, { state: "failed" })} display={undefined} />,
  )
  expect(html).toContain('role="alert"')
  expect(html).toContain("The phone keeps turning off by itself")
  expect(button(html, "Try again")).toBeDefined()
})

test("a phone that is off for a copy says so", () => {
  const work = { kind: "copy", since: 1 } as unknown as Device["work"]
  const html = draw(<Main {...props({ work })} display={undefined} />)
  expect(html).toContain("The phone is off while this runs")
})

test("the software, the live picture, the details, the camera and the place have pages of their own", () => {
  const android = draw(<AndroidPage {...props()} />)
  for (const text of ["The phone&#x27;s software", "The live screen", "Details", "ghcr.io/popcan-app/device:16"])
    expect(android).toContain(text)
  const camera = draw(<CameraPage {...props()} />)
  expect(camera).toContain('data-slot="camera-input-card"')
  expect(camera).toContain("Place")
})

const rules: RulesView = { default: "direct", hits: {}, problems: {}, rules: [], version: 1 }
const exit = { id: "x", name: "Home VPN", enabled: true, state: "up" } as ExitView
const backups: OwnBackupStatus = {
  bytes: 1,
  count: 1,
  places: 1,
  placesGood: 1,
  oneDisk: true,
  keySaved: true,
  next: 1_700_100_000,
  last: ownBackup({ created: 1_700_000_000 }),
}
const copies = {} as BackupStatus
const settings = (values: Record<string, string>) => ({
  ready: true,
  error: undefined,
  get: (k: string) => values[k] ?? "",
})
const ok = <T,>(data: T) => ({ data, error: undefined })
const broken = { data: undefined, error: new Error("no") }
const data = {
  phone,
  prefs: undefined,
  settings: settings({ "apps.grantAll": "true", "a11y.reading": "hidden" }),
  rules: ok(rules),
  exits: ok([exit]),
  backups: ok(backups),
  copies: ok(copies),
}
const item = (d: Parameters<typeof setupItems>[0], id: string) =>
  setupItems(d, 1_700_000_100_000).find((i) => i.id === id)

test("every part of the phone is reachable from its page, and a move from where it runs", () => {
  const several = { ...data, settings: settings({ "machines.enabled": "true" }) }
  const links = new Set(setupItems(several, 0).map((i) => i.href))
  const parts: readonly PhonePart[] = PHONE_PAGES.filter((p) => p !== "move")
  for (const part of parts) expect([part, links.has(phonePath(part))]).toEqual([part, true])
  expect(setupItems(data, 0).some((i) => i.id === "server")).toBe(false)
  for (const page of ["/internet", "/backups", "/settings/accessibility"]) expect(links.has(page)).toBe(true)
  expect(
    setupItems(data, 0)
      .slice(0, 4)
      .map((i) => i.id),
  ).toEqual(["internet", "backups", "permissions", "android"])
})

test("the rows say what holds now", () => {
  expect(item(data, "internet")).toMatchObject({ value: "Direct", warning: undefined })
  expect(item({ ...data, rules: ok({ ...rules, default: "x" }) }, "internet")?.value).toBe("Home VPN")
  expect(item(data, "backups")).toMatchObject({ warning: undefined })
  expect(item(data, "backups")?.value).toBeTruthy()
  expect(item(data, "permissions")?.value).toBe("Given without asking")
  const own = { ...data, prefs: { grantPermissions: "off" } as never }
  expect(item(own, "permissions")?.value).toBe("New apps ask you")
  expect(item(data, "android")?.value).toBe("50 B free")
  expect(item(data, "reading")?.value).toBe("Hidden")
  expect(item(data, "copies")?.description).toBe("No copies yet")
  const copied = { ...data, copies: ok({ ...copies, phoneCopy: 1_700_000_000 }) }
  expect(item(copied, "copies")?.description).toContain("Last one ")
})

test("a row warns when something is wrong, and when its answer did not come", () => {
  const down = { ...exit, state: "down", error: "handshake" } as ExitView
  expect(item({ ...data, exits: ok([down]) }, "internet")?.warning).toBe("1 VPN connection does not work")
  const backup = (more: Partial<OwnBackupStatus>) => item({ ...data, backups: ok({ ...backups, ...more }) }, "backups")
  expect(backup({ blocked: "key" })?.warning).toContain("key")
  expect(backup({ last: ownBackup({ status: "failed" }) })).toMatchObject({
    value: undefined,
    warning: "The last backup failed",
  })
  expect(backup({ next: undefined })?.warning).toBe("Automatic backups are off")
  expect(backup({ last: undefined })?.warning).toBe("There is no backup yet")
  expect(backup({ keySaved: false })?.warning).toBe("Save your backup key")
  expect(item({ ...data, phone: { ...phone, usedBytes: 96 } }, "space")?.warning).toContain("almost full")
  const none = {
    ...data,
    rules: broken,
    backups: broken,
    copies: broken,
    settings: { ready: false, error: new Error("no"), get: () => "" },
  }
  for (const id of ["internet", "backups", "permissions", "copies"])
    expect([id, item(none, id)?.warning]).toEqual([id, "This did not load. Open it to try again."])
})
