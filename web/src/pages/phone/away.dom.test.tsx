import { afterEach, expect, mock, test } from "bun:test"
import { click, until, type Mounted } from "../../testing/dom"
import { main, SEEN, server } from "../../testing/machines"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { heading, named, openPage, restore, serve, setNarrow } = await import("../../testing/page")
const { lasting } = await import("../machines/move-model")
const { t } = await import("../../i18n")
const { default: Phone } = await import("../phone")
const { default: Network } = await import("../network")

let app: Mounted | undefined

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  restore()
})

const says = (text: string) => until(() => document.body.textContent?.includes(text), text)

const overview = {
  apps: [],
  asks: 0,
  at: 0,
  auto: true,
  incoming: [],
  phone: { state: "running", connected: true, off: false, usedBytes: 50, allBytes: 100 },
  updates: 0,
}

const away = { code: "line", machine: "m_attic", since: SEEN }

const phone = (more: Record<string, object | (() => unknown)> = {}, device: object = { away }) =>
  serve({
    "/settings": [{ key: "machines.enabled", value: "true", kind: "bool", group: "devices", isSet: true }],
    "/device": {
      name: "Phone",
      kind: "phone",
      state: "running",
      connected: true,
      features: [],
      resources: {},
      ...device,
    },
    "/apps/workspaces": overview,
    "/machines": [main({ phone: false }), server({ state: "away", phone: true })],
    "/machines/m_attic/uses": [
      { kind: "phone", id: "phone" },
      { kind: "task", id: "run_1", title: "Greenleaf" },
    ],
    ...more,
  })

test("a phone whose server is away keeps what was known last and offers nothing that cannot work", async () => {
  setNarrow(false)
  phone()
  app = await openPage("/phone", Phone)
  await says(t("machines.phone.away.line.title"))
  await says("Attic has not answered since")
  await says("On, ")
  await says("Greenleaf")
  expect(document.querySelector('[data-slot="page-header-extra"] [data-slot="more-menu"]')).toBeNull()
  expect(document.querySelector("video, canvas")).toBeNull()
  await click(named(t("machines.phone.away.look"))!)
  await until(() => location.pathname === "/settings/servers/one/m_attic", "the server")
})

for (const code of ["version", "replaced", "moved"] as const)
  test(`the phone page says why its server cannot be used: ${code}`, async () => {
    phone({}, { away: { ...away, code } })
    app = await openPage("/phone", Phone)
    await says(t(`machines.phone.away.${code}.title`))
    expect(named(t("machines.phone.away.lost"))).toBeUndefined()
  })

test("an update that waits for the phone's server goes on by itself", async () => {
  phone({}, { away, work: { kind: "update", since: 1 }, created: "2026-12-01T10:00:00Z", image: "x", id: "d" })
  app = await openPage("/phone/android", Phone)
  await says(t("machines.phone.away.update"))
  app.unmount()
  document.body.replaceChildren()
  app = await openPage("/phone", Phone)
  await says(t("machines.phone.away.update"))
})

test("an update does not go on while another Popcan has the phone", async () => {
  phone({}, { away: { ...away, code: "replaced" }, work: { kind: "update", since: 1 } })
  app = await openPage("/phone", Phone)
  await says(t("machines.phone.away.replaced.title"))
  expect(document.body.textContent).not.toContain(t("machines.phone.away.update"))
})

test("a list read before the phone's server fell silent says from when it is", async () => {
  setNarrow(false)
  let readAt: string | undefined = String(SEEN)
  phone(
    {
      "/device/notifications": () =>
        new Response("[]", {
          headers: { "Content-Type": "application/json", ...(readAt && { "X-Popcan-Read-At": readAt }) },
        }),
    },
    {},
  )
  app = await openPage("/phone/notifications", Phone)
  await says("may be out of date")
  await says(t("machines.phone.old.text"))
  app.unmount()
  document.body.replaceChildren()
  readAt = undefined
  app = await openPage("/phone/notifications", Phone)
  await says(t("devices.notifications.empty"))
  expect(document.body.textContent).not.toContain("may be out of date")
})

test("the page of one screen has no screen and no start while the server is away", async () => {
  phone({}, { away, state: "stopped" })
  app = await openPage("/phone/screen", Phone)
  await says(t("machines.phone.away.line.title"))
  expect(document.querySelector("video, canvas")).toBeNull()
  expect(named(t("apps.phone.turnOn"))).toBeUndefined()
})

const place = (made: boolean, machine = "m_living") => ({
  machine,
  made,
  places: [
    { machine: "m_living", name: "Living room", main: true, problems: [] },
    { machine: "m_attic", name: "Attic", main: false, problems: [{ code: "line", hard: false }] },
    { machine: "m_small", name: "Small", main: false, problems: [{ code: "memory", hard: true }] },
  ],
})

test("a phone that is not made yet gets its server, and logins are explained first", async () => {
  const sent = phone(
    {
      "/device/place": place(false),
      "/device/logins": { machine: "", asked: [] },
      "PUT /device/place": place(false, "m_attic"),
    },
    {},
  )
  app = await openPage("/phone/server", Phone)
  await says(t("machines.phone.place.choose"))
  const radios = [...document.querySelectorAll<HTMLElement>("[role=radio]")]
  expect(radios.map((r) => r.hasAttribute("disabled"))).toEqual([false, false, true])
  expect(document.body.textContent).not.toContain(t("machines.phone.place.logins"))
  await click(radios[1]!)
  await says(t("machines.phone.place.logins"))
  await click(named(t("common.action.save"))!)
  await until(() => sent.length === 1, "the place")
  expect(sent[0]).toMatchObject({ path: "/device/place", body: { machine: "m_attic" } })
})

test("logins that stopped are said on the phone and allowed again by the owner", async () => {
  const asked = [
    { entry: "e1", title: "Bankly", target: "com.example.bank", askedAt: SEEN },
    { entry: "e2", title: "RailGo", target: "com.example.rail", askedAt: SEEN, sentAt: SEEN, filledAt: SEEN },
    { entry: "e3", title: "Tickets", target: "com.example.tickets", askedAt: SEEN, sentAt: SEEN, filledAt: SEEN - 60 },
  ]
  const sent = phone(
    {
      "/device/place": place(true, "m_attic"),
      "/device/logins": { machine: "m_attic", stoppedAt: SEEN, asked },
      "PUT /device/logins": { machine: "m_attic", asked },
    },
    { state: "stopped" },
  )
  app = await openPage("/phone", Phone)
  await click(await until(() => named(t("machines.phone.logins.stopped.look")), "the way to it"))
  await says("Your phone runs on Attic")
  await says("Bankly")
  await says("RailGo")
  for (const words of [", not sent", ", filled in", ", sent there but not filled in"]) await says(words)
  await click(named(t("machines.phone.logins.stopped.go"))!)
  await until(() => sent.length === 1, "the answer")
  expect(sent[0]).toMatchObject({ path: "/device/logins", body: { on: true } })
})

const net = {
  "/network/rules": { default: "direct", version: 1, hits: {}, problems: {}, rules: [] },
  "/network/resolvers": [],
}
const exit = {
  id: "m-attic",
  kind: "machine",
  name: "Attic",
  enabled: true,
  state: "down",
  error: "",
  routes: [{ kind: "default" }],
  tags: [],
  country: "",
  latencyMs: 0,
  rx: 0,
  tx: 0,
}

test("servers stand among the places of the internet and not among the VPNs", async () => {
  phone({ ...net, "/network/exits": [exit], "/network/dns": undefined as never })
  app = await openPage("/internet?view=vpn", Network)
  await says(t("internetp.servers.title"))
  await says(t("internetp.servers.later"))
  await says(t("internetp.vpn.empty.title"))
  expect(document.querySelector('a[href="/settings/servers/one/m_attic"]')?.textContent).toContain(
    t("machines.state.away"),
  )
  expect(heading).toBeDefined()
})

test("with several servers turned off nothing speaks of them", async () => {
  phone({ ...net, "/network/exits": [], "/settings": [] }, {})
  app = await openPage("/internet?view=vpn", Network)
  await says(t("internetp.vpn.empty.title"))
  expect(document.body.textContent).not.toContain(t("internetp.servers.title"))
})

test("a phone elsewhere is deleted after a question", async () => {
  const sent = phone(
    {
      "/device/place": place(true, "m_attic"),
      "/device/logins": { machine: "m_attic", asked: [] },
      "DELETE /device/place": place(false, "m_attic"),
    },
    {},
  )
  app = await openPage("/phone/server", Phone)
  await says(t("machines.phone.place.onText"))
  await click(named(t("common.action.delete"))!)
  await says(t("machines.phone.delete.title", { name: "Attic" }))
  await says(t("machines.phone.delete.text"))
  expect(sent).toEqual([])
  await click(named(t("machines.phone.delete.label"))!)
  await until(() => sent.length === 1, "the deletion")
  expect(sent[0]).toMatchObject({ path: "/device/place" })
})

const STEPS = ["check", "pull", "prepare", "warm", "stop", "last", "compare", "trial", "switch", "confirm", "sweep"]
const target = (machine: string, name: string, more: object = {}) => ({
  machine,
  name,
  main: false,
  here: false,
  problems: [],
  bytes: 5 * 1024 ** 3,
  seconds: 360,
  pause: 180,
  ...more,
})
const targets = [target("m_living", "Living room", { main: true, here: true }), target("m_attic", "Attic")]
const move = (more: object = {}) => ({
  id: "j1",
  kind: "move",
  step: "warm",
  steps: STEPS,
  status: "running",
  code: "",
  stopping: false,
  from: "m_living",
  to: "m_attic",
  started: SEEN,
  ended: 0,
  bytes: 1024 ** 3,
  total: 5 * 1024 ** 3,
  ...more,
})
const here = { "/device/place": place(true), "/device/logins": { machine: "", asked: [] } }

test("before the phone moves its page says how long it is off and what happens meanwhile", async () => {
  const sent = phone({ ...here, "/device/move": { targets }, "POST /device/move": move() }, {})
  app = await openPage("/phone/server", Phone)
  await click(await until(() => named(t("machines.phone.move.go")), "the way to the move"))
  await until(() => location.pathname === "/phone/move", "the page of the move")
  for (const text of ["5.0 GB", "about 6 minutes", "about 3 minutes"]) await says(text)
  await says(t("machines.phone.move.know.logins"))
  await says(t("machines.phone.move.know.back", { name: "Living room" }))
  await click(await until(() => named(t("machines.phone.move.do")), "the move"))
  await until(() => location.pathname === "/phone/server", "where it runs")
  expect(sent).toEqual([{ method: "POST", path: "/device/move", body: { machine: "m_attic" } }])
})

test("a phone that moves says so everywhere, and the move is stopped after a question", async () => {
  const sent = phone(
    { ...here, "/device/move": { targets, job: move() }, "POST /device/move/stop": move({ stopping: true }) },
    {},
  )
  app = await openPage("/phone", Phone)
  await says("Your phone moves to Attic")
  await click(await until(() => named(t("machines.phone.move.look")), "how far it is"))
  await says("1.0 GB of 5.0 GB")
  expect(document.querySelector('[aria-current="step"]')?.textContent).toContain(t("machines.phone.move.phase.warm"))
  await click(await until(() => named(t("machines.phone.move.stop.do")), "the stop"))
  await says("Your phone stays on Living room as it is.")
  expect(sent).toEqual([])
  await click(named(t("machines.phone.move.stop.do"), '[role="alertdialog"] button')!)
  await until(() => sent.length === 1, "the stop")
})

test("a move of the phone that went back says why, and an old one is no longer said", async () => {
  const ended = Date.now() / 1000 - 60
  const failed = move({ status: "back", code: "trial", ended })
  phone({ ...here, "/device/move": { targets, job: failed } }, {})
  app = await openPage("/phone/server", Phone)
  await says("Your phone is still on Living room")
  await says(t("machines.phone.move.why.trial"))
  app.unmount()
  phone({ ...here, "/device/move": { targets, job: { ...failed, ended: ended - 200_000 } } }, {})
  app = await openPage("/phone/server", Phone)
  await says("Your phone runs on Living room")
  expect(document.body.textContent).not.toContain(t("machines.phone.move.why.trial"))
})

test("a phone of a lost server starts where it was before only when the owner says that the other one is off", async () => {
  const back = { machine: "m_living", since: SEEN, until: SEEN + 604_800, loses: true }
  const sent = phone(
    {
      ...here,
      "/device/place": place(false),
      "/device/move": { targets, back },
      "POST /device/move/back": move({ kind: "reclaim" }),
    },
    {},
  )
  app = await openPage("/phone/server", Phone)
  await click(await until(() => named("Go back to Living room"), "the way back"))
  await says(t("machines.phone.back.askLostText"))
  await click(named(t("machines.phone.back.confirmLost"))!)
  await until(() => sent.length === 1, "the way back")
  expect(sent[0]).toMatchObject({ path: "/device/move/back" })
})

test("an older phone starts only by the owner's word while a newer one may be on a silent server", async () => {
  const sent = phone({ ...here, "/device/move": { targets, asks: ["m_attic"] }, "POST /device/move/off": {} }, {})
  app = await openPage("/phone/server", Phone)
  await says(t("machines.phone.older.title", { names: "Attic" }))
  await click(named(t("machines.phone.older.do"))!)
  await until(() => sent.length === 1, "the word")
  expect(sent[0]?.path).toBe("/device/move/off")
})

test("a move to another processor says what happens to each app, and takes a file for one that would be off", async () => {
  const across = [targets[0]!, target("m_attic", "Attic", { crosses: true })]
  let fate = "off"
  const sent = phone(
    {
      ...here,
      "/device/move": { targets: across },
      "/device/move/m_attic/apps": () => [
        { package: "com.maple.notes", abis: [], fate: "runs" },
        { package: "com.birch.bank", abis: ["arm64-v8a"], fate },
      ],
      "PUT /device/move/m_attic/apps/com.birch.bank": () => {
        fate = "file"
        return {}
      },
    },
    {},
  )
  app = await openPage("/phone/move", Phone)
  await says(t("machines.phone.move.apps.off.title", { count: 1 }))
  await says(t("machines.phone.move.apps.runs", { count: 1 }))
  const input = document.querySelector<HTMLInputElement>('input[type="file"]')!
  Object.defineProperty(input, "files", { value: [new File(["x"], "bank.apk")] })
  input.dispatchEvent(new Event("change", { bubbles: true }))
  await says(t("machines.phone.move.apps.file", { count: 1 }))
  expect(sent.map((s) => s.path)).toEqual(["/device/move/m_attic/apps/com.birch.bank"])
  expect(document.body.textContent).not.toContain(t("machines.phone.move.apps.off.text"))
})

test("a phone that goes back from a lost server waits until that one is off, not the one it goes to", async () => {
  const job = move({ kind: "reclaim", step: "check", code: "off", from: "m_attic", to: "m_living" })
  const sent = phone(
    {
      ...here,
      "/device/place": place(false),
      "/device/move": { targets, job },
      "POST /device/move/off": job,
      "POST /device/move/stop": job,
    },
    {},
  )
  app = await openPage("/phone/server", Phone)
  await says(t("machines.phone.move.stuck.title", { name: "Attic" }))
  expect(document.body.textContent).not.toContain(t("machines.phone.move.stuck.title", { name: "Living room" }))
  expect(document.body.textContent).not.toContain(t("machines.phone.place.choose"))
  await click(named(t("machines.phone.move.stuck.do", { name: "Attic" }))!)
  await click(named(t("common.action.cancel"))!)
  await until(() => sent.length === 2, "the word and the stop")
  expect(sent.map((s) => s.path)).toEqual(["/device/move/off", "/device/move/stop"])
})

test("a phone that may still run on a silent server starts here only by the owner's word", async () => {
  const stuck = move({ step: "trial", code: "off" })
  const sent = phone({ ...here, "/device/move": { targets, job: stuck }, "POST /device/move/off": stuck }, {})
  app = await openPage("/phone/server", Phone)
  await says(t("machines.phone.move.stuck.text"))
  await click(named(t("machines.phone.move.stuck.do", { name: "Attic" }))!)
  await until(() => sent.length === 1, "the word")
  expect(sent[0]?.path).toBe("/device/move/off")
})

test("a server where another phone lies says what can be done, and the way back what a move does to it", async () => {
  const some = [
    targets[0]!,
    target("m_attic", "Attic", { problems: [{ code: "taken", hard: true }] }),
    target("m_barn", "Barn", { way: true }),
  ]
  const others = [{ machine: "m_attic", known: false, same: true, half: false, state: "stopped", copies: 0 }]
  phone({ ...here, "/device/move": { targets: some, others } }, {})
  app = await openPage("/phone/move", Phone)
  await says(t("machines.problem.taken"))
  await says(t("machines.phone.move.know.way", { name: "Barn" }))
  await says(t("machines.phone.move.timeLess", { time: lasting(360) }))
  expect(named(t("machines.phone.other.useAsk", { name: "Attic" }))).toBeDefined()
  expect(named(t("machines.phone.other.ask", { name: "Attic" }))).toBeDefined()
})

test("a phone Popcan does not know on another server is deleted only after a question", async () => {
  const others = [{ machine: "m_attic", known: false, same: false, state: "stopped" }]
  const sent = phone({ ...here, "/device/move": { targets, others }, "DELETE /device/move/m_attic/phone": {} }, {})
  app = await openPage("/phone/server", Phone)
  await says(t("machines.phone.other.unknown"))
  await click(named(t("machines.phone.other.ask", { name: "Attic" }))!)
  await says(t("machines.phone.other.askText"))
  expect(sent).toEqual([])
  await click(named(t("common.action.delete"), '[role="alertdialog"] button')!)
  await until(() => sent.length === 1, "the deletion")
})

test("a phone that is off for its move is not offered to be turned on", async () => {
  const stopped = { ...overview, phone: { ...overview.phone, state: "stopped", connected: false } }
  const more = { ...here, "/apps/workspaces": stopped }
  phone({ ...more, "/device/move": { targets, job: move({ step: "last" }) } }, { state: "stopped" })
  app = await openPage("/phone", Phone)
  await says("Your phone moves to Attic")
  expect(named(t("apps.phone.turnOn"))).toBeUndefined()
  app.unmount()
  document.body.replaceChildren()
  phone({ ...more, "/device/move": { targets } }, { state: "stopped" })
  app = await openPage("/phone", Phone)
  await until(() => named(t("apps.phone.turnOn")), "the way to turn it on")
})
