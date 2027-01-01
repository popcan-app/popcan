import { afterEach, expect, test } from "bun:test"
import { serverAppsRemove, type ReleaseStatus, type SystemMachine } from "../../api/api.gen"
import { t } from "../../i18n"
import { click, until } from "../../testing/dom"
import { detail, main, server } from "../../testing/machines"
import { control, openPage, Refusal, says, there } from "../../testing/settings-page"
import { kernel, LOOKED, machine, update } from "../../testing/system-updates"
import { useFailure } from "../../lib/act"
import { OneServer, Servers } from "../machines"
import { PREPARE, SETUP } from "../machines/model"
import type { BodyProps } from "./body"
import { System } from "./system"
import { updateHead } from "./system-updates-model"

let page: ReturnType<typeof openPage> | undefined
afterEach(async () => {
  page?.close()
  page = openPage(() => null, {})
  await serverAppsRemove({ app: "none" })
  page.close()
  page = undefined
})

const UPDATES = "/api/v1/system/updates"
const about = {
  "GET /api/v1/system/about": { version: "1.12.0", started: LOOKED, versions: [] },
  "GET /api/v1/system/doctor": [{ id: "memory", status: "ok", detail: "4 GiB" }],
}
const updates = (...machines: SystemMachine[]) => ({ [`GET ${UPDATES}`]: { listedAt: LOOKED, machines } })
const Told = (props: BodyProps) => (
  <>
    <System {...props} />
    <p>{useFailure()?.text}</p>
  </>
)
const open = (over: Partial<SystemMachine>, more: Record<string, unknown> = {}, narrow = false) => {
  page = openPage(Told, { ...about, ...updates(machine(over)), ...more }, { narrow })
}
const sent = () => page!.asked
const W = "settings.system.updates" as const

test("a server without updates says only that it runs", async () => {
  open({})
  await says("Popcan 1.12.0 is running")
  await says(t(`${W}.none`))
  await says("3.25.1")
})

for (const narrow of [false, true])
  test(`small updates are installed with one press (${narrow ? "phone" : "desk"})`, async () => {
    open({ updates: [update({ holes: ["CVE-2026-1"] })] }, {}, narrow)
    await says(t(`${W}.ready.title`))
    await click(await there(t(`${W}.inside`)))
    await says(t(`${W}.closes`, { count: 1, names: "CVE-2026-1" }))
    await click(await there(t(`${W}.install`)))
    await until(() => sent().length === 1, "the order")
    expect(sent()).toEqual([{ method: "POST", path: `${UPDATES}/install`, body: {} }])
  })

test("a hole that an update closes comes before a smaller trouble", async () => {
  open({ updates: [update(), kernel], holes: 2 })
  await says(t(`${W}.hole.title`, { count: 2 }))
  await says(t(`${W}.ready.more`))
})

test("a failing check comes before an update", async () => {
  open(
    { updates: [update()], holes: 1 },
    { "GET /api/v1/system/doctor": [{ id: "binder", status: "fail", detail: "no binder" }] },
  )
  await says("The server needs you: Binder")
})

test("a new kernel needs a restart that is asked for", async () => {
  open({ updates: [kernel], restart: "kernel" })
  await says(t(`${W}.kernelReady.title`))
  await click(await there(t(`${W}.restart`)))
  await says(t(`${W}.ask.text`))
  expect(sent()).toEqual([])
  await click(await there(t(`${W}.restart`)))
  await until(() => sent().length === 1, "the restart")
  expect(sent()).toEqual([{ method: "POST", path: `${UPDATES}/restart`, body: { when: "now" } }])
})

test("a restart waits for work that must end, and names it", async () => {
  open({ restart: "programs", busy: ["backup", "chats"] })
  await says(t(`${W}.restartDue.title`))
  await click(await there(t(`${W}.restart`)))
  await says(t(`${W}.ask.busyText`, { names: t(`${W}.busy.backup`) }))
  await click(await there(t(`${W}.ask.close`)))
  expect(sent()).toEqual([])
})

test("a restart that cuts something off says what", async () => {
  open({ restart: "modules", busy: ["call", "runs"] })
  await click(await there(t(`${W}.restart`)))
  await says(t(`${W}.ask.used`, { names: "a call and a task" }))
  await click(await there(t(`${W}.ask.cut`)))
  await until(() => sent().length === 1, "the restart")
  expect(sent()[0]?.body).toEqual({ when: "now", anyway: true })
})

test("a restart can wait until nobody uses the server, and be taken back", async () => {
  let quiet = false
  open(
    {},
    {
      [`GET ${UPDATES}`]: () => ({ listedAt: 0, machines: [machine({ restart: "kernel", quiet })] }),
      [`POST ${UPDATES}/restart`]: (body: { when: string }) => {
        quiet = body.when === "quiet"
        return undefined
      },
    },
  )
  await click(await there(t(`${W}.quiet`)))
  await says(t(`${W}.waits.title`))
  await click(await there(t(`${W}.not`)))
  await says(t(`${W}.kernelReady.title`))
  expect(sent().map((a) => a.body)).toEqual([{ when: "quiet" }, { when: "not" }])
})

const DOING = { look: "looking", update: "updating", restart: "restarting", settle: "settling" } as const
for (const [doing, word] of Object.entries(DOING))
  test(`work on the server is said and offers no second one: ${doing}`, async () => {
    open({ doing: doing as keyof typeof DOING, updates: [update()] })
    await says(t(`${W}.${word}.title`))
    expect(control(t(`${W}.install`))).toBeUndefined()
    expect(control(t(`${W}.look`))).toBeUndefined()
  })

test("a server that stays away after a restart says what to do", () => {
  const m = machine({ doing: "restart" })
  expect(updateHead(m, 0, 60_000)?.title).toBe(t(`${W}.restarting.title`))
  const long = updateHead(m, 0, 12 * 60_000)
  expect(long?.title).toBe(t(`${W}.long.title`))
  expect(long?.text).toBe(t(`${W}.long.text`, { minutes: 12 }))
})

const CODES = {
  offline: "offline",
  unwell: "unwell",
  "disk-full": "diskFull",
  "boot-full": "bootFull",
  "no-kernel": "noKernel",
  failed: "failed",
  "went-back": "wentBack",
  "cut-off": "cutOff",
  "no-way-back": "noWayBack",
  lost: "lost",
} as const
for (const [code, word] of Object.entries(CODES))
  test(`an update that did not work says why and can be tried again: ${code}`, async () => {
    open({ updates: [update()], last: { do: "update", code: code as keyof typeof CODES, endedAt: LOOKED } })
    await says(t(`${W}.why.${word}`))
    await click(await there(t(`${W}.again`)))
    await until(() => sent().length === 1, "the second try")
    expect(sent()[0]?.path).toBe(`${UPDATES}/install`)
  })

test("a failure is forgotten once nothing waits, except when there was no way back", () => {
  const last = { do: "update", code: "failed" } as const
  expect(updateHead(machine({ last }), LOOKED * 1000)).toBeUndefined()
  expect(updateHead(machine({ last: { ...last, code: "no-way-back" } }), LOOKED * 1000)?.status).toBe("error")
})

test("when Alpine has not answered for days nobody knows whether something waits", async () => {
  open({ checkedAt: LOOKED - 9 * 86_400, failedAt: LOOKED })
  await says(t(`${W}.blind.title`))
  await click(await there(t(`${W}.look`)))
  await until(() => sent().length === 1, "the look")
  expect(sent()).toEqual([{ method: "POST", path: `${UPDATES}/check`, body: {} }])
})

const ERRORS = {
  unavailable: "unavailable",
  away: "away",
  doing: "doing",
  busy: "busy",
  used: "used",
  nothing: "nothing",
  "service-time": "serviceTime",
} as const
for (const [code, word] of Object.entries(ERRORS))
  test(`a refusal is said in plain words: ${code}`, async () => {
    open({ updates: [update()] }, { [`POST ${UPDATES}/install`]: new Refusal(409, { code, detail: "no" }) })
    await click(await there(t(`${W}.install`)))
    await says(t(`${W}.error.${word}`))
  })

test("a server nobody takes care of says what to run", async () => {
  open({ state: "unknown" })
  await says(t(`${W}.unknown`))
  await says(SETUP)
})

for (const setup of ["files", "parts", "settings"] as const)
  test(`a setup that is due says why and has its command: ${setup}`, async () => {
    open({ setup })
    await says(t(`${W}.setup.title`))
    await says(t(`${W}.setup.${setup}`))
    await says(SETUP)
    expect(document.body.textContent).not.toContain("--helper")
    expect(document.body.textContent?.includes(t(`${W}.restart`))).toBe(setup === "settings")
    page?.close()
    page = openPage(
      OneServer,
      {
        "GET /api/v1/machines/m_attic": detail(),
        ...updates(machine({ machine: "m_living" }), joined({ updates: [], restart: undefined, setup })),
      },
      { item: "m_attic" },
    )
    await says(t(`${W}.setup.${setup}`))
    await says(PREPARE)
  })

const release = (over: Partial<ReleaseStatus>) => ({
  "GET /api/v1/release": { kind: "release", version: "1.12.0", checkedAt: LOOKED, tested: {}, ...over },
})
const R = "settings.system.release" as const

test("a new version of Popcan comes with its command", async () => {
  open({}, release({ next: { digest: "sha256:1", version: "1.13.0" } }))
  await says(t(`${R}.title`))
  await says(t(`${R}.next`, { version: "1.13.0" }))
  expect(document.querySelector("code")?.textContent).toBe("popcan-server")
})

test("a version that Popcan did not sign is not offered", async () => {
  open({}, release({ problem: "signature" }))
  await says(t(`${R}.signature.text`))
  expect(document.querySelector("code")).toBeNull()
})

test("a registry that is away and an own build are said at the version", async () => {
  open({}, release({ problem: "away" }))
  await says(t(`${R}.away`))
  page?.close()
  open({}, release({ kind: "own" }))
  await says(t(`${R}.own`))
})

const joined = (over: Partial<SystemMachine> = {}) =>
  machine({ machine: "m_attic", name: "Attic", main: false, updates: [kernel], restart: "kernel", ...over })

test("another server has its own updates and names itself before its restart", async () => {
  page = openPage(
    OneServer,
    { "GET /api/v1/machines/m_attic": detail(), ...updates(machine({ machine: "m_living" }), joined()) },
    { item: "m_attic" },
  )
  await click(await there(t(`${W}.restart`)))
  await says(t(`${W}.ask.nameTitle`, { name: "Attic" }))
  await says(t(`${W}.ask.otherText`))
  await click(await there(t(`${W}.restart`)))
  await until(() => sent().length === 1, "the restart")
  expect(sent()[0]?.body).toEqual({ machine: "m_attic", when: "now" })
})

test("another server that stays away after its restart says so, and one never heard of shows no empty rows", async () => {
  const seenAt = new Date(2026, 11, 5, 14, 40).getTime() / 1000
  const away = { "GET /api/v1/machines/m_attic": detail({ state: "away", way: "none", seenAt }) }
  page = openPage(OneServer, { ...away, ...updates(joined({ state: "away", doing: "restart" })) }, { item: "m_attic" })
  await says(t(`${W}.long.text`, { minutes: 20 }))
  page.close()
  page = openPage(
    OneServer,
    { ...away, ...updates(joined({ state: "away", alpine: "", kernel: "", updates: [], restart: undefined })) },
    { item: "m_attic" },
  )
  await says("Attic is away")
  await until(() => document.body.textContent?.includes(t("machines.one.settings.title")), "the page")
  expect(document.body.textContent).not.toContain(t(`${W}.alpine`))
})

test("the list of servers marks the one with an update", async () => {
  page = openPage(Servers, {
    "GET /api/v1/machines": [main(), server()],
    ...updates(machine({ machine: "m_living" }), joined()),
  })
  await says(t(`${W}.waiting`, { count: 1 }))
  expect(document.querySelector('a[href$="/m_living"]')?.textContent).toContain(t("machines.state.works"))
})
