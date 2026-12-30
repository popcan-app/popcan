import { afterEach, expect, test } from "bun:test"
import { t } from "../../i18n"
import { testing as erasing, useErased } from "../../lib/erased"
import { bytes } from "../../lib/format"
import { hasOpenText, noteText } from "../../lib/kept-text"
import { endRestart, useRestarting } from "../../lib/restart"
import { ownBackup } from "../../testing/backups"
import { click, until } from "../../testing/dom"
import { main, server } from "../../testing/machines"
import { control, field, openPage, Refusal, says, there, type } from "../../testing/settings-page"
import { Log } from "./log"
import { Storage } from "./storage"
import { System } from "./system"
import { Upkeep } from "./upkeep"

let page: ReturnType<typeof openPage> | undefined
afterEach(() => {
  page?.close()
  page = undefined
  endRestart()
  erasing.clear()
})

const at = (day: number, hour: number) => new Date(2026, 11, day, hour, 12).getTime() / 1000
const GB = 1e9
const usage = {
  diskFree: 41 * GB,
  diskTotal: 80 * GB,
  threshold: 85,
  parts: [
    { id: "backups", bytes: 9 * GB },
    { id: "logs", bytes: GB },
  ],
}
const night = {
  failed: 0,
  holding: false,
  open: false,
  running: false,
  nextStart: at(6, 3),
  nextEnd: at(6, 5),
  last: { started: at(5, 3), ended: at(5, 4), entries: [] },
  jobs: [
    { job: "cleanup", last: { job: "cleanup", status: "done", count: 640e6, started: at(5, 3), ended: at(5, 4) } },
  ],
}
const system = {
  "GET /api/v1/system/about": {
    version: "1.12.0",
    started: at(5, 9),
    versions: [{ part: "popcan", version: "1.12.0", since: at(1, 9) }],
  },
  "GET /api/v1/system/doctor": [{ id: "memory", status: "ok", detail: "4 GiB" }],
  "GET /api/v1/system/restart": { possible: true, started: at(5, 9), stopped: [] },
  "GET /api/v1/storage": usage,
  "GET /api/v1/upkeep": night,
}
const settings = { "upkeep.every": "daily", "upkeep.start": "03:00" }

const Panel: typeof System = (props) => (useRestarting() ? <p>the page about the restart</p> : <System {...props} />)

const Emptied: typeof Storage = (props) => (useErased() ? <p>the page about nothing left</p> : <Storage {...props} />)

for (const narrow of [false, true])
  test(`the system says what runs and since when (${narrow ? "phone" : "desk"})`, async () => {
    page = openPage(System, system, { settings, narrow })
    await says("Popcan 1.12.0 is running")
    await says("All checks are fine.")
    await says("Every day, 03:00")
    await says("Running since today, 09:12")
  })

test("a restart is asked for, gives its place to the page about it and tells what stopped halfway", async () => {
  let started = at(5, 9)
  const stopped = [{ kind: "run", id: "r1", title: "weather/today" }]
  page = openPage(
    Panel,
    {
      ...system,
      "GET /api/v1/system/restart": () => ({ possible: true, started, stopped: started > at(5, 9) ? stopped : [] }),
      "POST /api/v1/system/restart": () => {
        started = at(5, 14)
        return undefined
      },
    },
    { settings },
  )
  await says("Running since")
  await click(await there("Restart"))
  await says("The phone goes on running.")
  await click(await there("Restart"))
  await says("the page about the restart")
  expect(page.asked).toEqual([{ method: "POST", path: "/api/v1/system/restart", body: undefined }])
  page.close()
  endRestart()
  page = openPage(
    System,
    { ...system, "GET /api/v1/system/restart": { possible: true, started, stopped } },
    { settings },
  )
  await says("A task stopped halfway: weather/today")
}, 15_000)

test("a host that starts nothing again gets the command", async () => {
  page = openPage(
    System,
    { ...system, "GET /api/v1/system/restart": { possible: false, started: at(5, 9), stopped: [] } },
    { settings },
  )
  await says("podman restart popcan")
  expect(control("Restart")).toBeUndefined()
})

test("a failing check is the head of the page and stands open", async () => {
  page = openPage(
    System,
    { ...system, "GET /api/v1/system/doctor": [{ id: "binder", status: "fail", detail: "no binder" }] },
    { settings },
  )
  await says("The server needs you: Binder")
  await says("no binder")
})

test("a job that was not done is tried again alone", async () => {
  const failed = { job: "phoneImage", status: "failed", started: at(5, 3), ended: at(5, 3) }
  page = openPage(
    Upkeep,
    {
      "GET /api/v1/upkeep": {
        ...night,
        failed: 2,
        jobs: [
          ...night.jobs,
          { job: "phoneImage", last: failed },
          { job: "phoneCopy", last: { ...failed, job: "phoneCopy", status: "skipped", code: "no-space" } },
        ],
      },
    },
    { settings, narrow: true },
  )
  await says("2 jobs were not done.")
  await there("Free up space")
  await click(await there("Try The phone's system again"))
  expect(page.asked).toEqual([{ method: "POST", path: "/api/v1/upkeep/run", body: { job: "phoneImage" } }])
})

test("the log is asked for problems and older lines", async () => {
  const asked: string[] = []
  page = openPage(Log, {
    "GET /api/v1/system/log": (_: unknown, q: URLSearchParams) => {
      asked.push(q.toString())
      return q.get("before")
        ? { lines: [{ n: 1, at: at(4, 9) * 1000, from: "mail", level: "info", text: "older" }] }
        : { lines: [{ n: 2, at: at(5, 9) * 1000, from: "phone", level: "error", text: "stopped" }], next: 2 }
    },
  })
  await says("Failed: ")
  await click(await there("Show more"))
  await says("older")
  await says("Yesterday")
  expect(asked.at(-1)).toContain("before=2")
})

test("clean-up takes only what is ticked", async () => {
  page = openPage(Storage, {
    "GET /api/v1/storage": usage,
    "GET /api/v1/storage/cleanup": [
      { id: "runs", kind: "logs", count: 3, bytes: 100, days: 90 },
      { id: "temp", kind: "other", count: 2, bytes: 200 },
    ],
    "POST /api/v1/storage/cleanup": { freed: 200 },
  })
  await says("Old run history")
  await click(document.querySelector("[role=checkbox]")!)
  await click([...document.querySelectorAll("button")].find((b) => b.textContent?.startsWith("Clean up"))!)
  await says("Freed")
  expect(page.asked).toEqual([{ method: "POST", path: "/api/v1/storage/cleanup", body: { items: ["temp"] } }])
})

test("erasing waits for the word, and for the tunnel to end", async () => {
  page = openPage(Storage, { "GET /api/v1/storage": usage, "GET /api/v1/tunnel": { state: "off", tokenUrl: "" } })
  await click(await there("Erase"))
  await says("Goes for good")
  expect(control("Erase everything")).toHaveProperty("disabled", true)
  await type(await field("Type erase to go on"), "erase")
  expect(control("Erase everything")).toHaveProperty("disabled", false)
  page.close()
  page = openPage(Storage, {
    "GET /api/v1/storage": usage,
    "GET /api/v1/tunnel": { state: "connected", tokenUrl: "", panel: "lab.example.net" },
  })
  await click(await there("Erase"))
  await says("lab.example.net")
  expect(control("Erase everything")).toBeUndefined()
})

test("erasing names the apps on the server only while there can be some", async () => {
  const answers = { "GET /api/v1/storage": usage, "GET /api/v1/tunnel": { state: "off", tokenUrl: "" } }
  for (const on of ["false", "true"]) {
    page = openPage(Storage, answers, { settings: { "serverapps.enabled": on } })
    await click(await there("Erase"))
    await says("Goes for good")
    expect(document.body.textContent?.includes(t("settings.erase.goes.apps"))).toBe(on === "true")
    page.close()
  }
})

test("erasing waits until the other servers are removed", async () => {
  page = openPage(
    Storage,
    {
      "GET /api/v1/storage": usage,
      "GET /api/v1/tunnel": { state: "off", tokenUrl: "" },
      "GET /api/v1/machines": [main(), server()],
    },
    { settings: { "machines.enabled": "true" } },
  )
  await click(await there("Erase"))
  await says(t("settings.erase.servers", { names: "Attic", count: 1 }))
  expect(control("Erase everything")).toBeUndefined()
  expect(control(t("settings.erase.openServers"))).toBeDefined()
})

test("a new Android on its way stands at the phone's software", async () => {
  const download = { state: "downloading", update: true, bytes: 5, since: 1, movedAt: 1 }
  page = openPage(System, { ...system, "GET /api/v1/device": { state: "running", download } }, { settings })
  await says(t("apps.phone.download.updateTitle"))
})

const checks = (...rest: object[]) => ({ ...system, "GET /api/v1/system/doctor": rest })

for (const narrow of [false, true])
  test(`a server short of memory says so at the top, with the checks open (${narrow ? "phone" : "desk"})`, async () => {
    page = openPage(System, checks({ id: "memory", status: "warn", detail: "2 GiB", short: true, freeMiB: 300 }), {
      settings,
      narrow,
    })
    await says(t("settings.system.memory.title"))
    await says(t("settings.system.memory.text", { free: bytes(300 * (1 << 20)) }))
    expect(document.querySelector('[aria-expanded="true"]')?.textContent).toContain(t("settings.system.health"))
    await click(await there(t("a11y.alerts.open")))
    expect(location.pathname).toBe("/phone")
  })

test("a small server, or memory nobody can read, is no memory that is short now", async () => {
  page = openPage(System, checks({ id: "memory", status: "warn", detail: "cannot read" }), { settings })
  await says("Popcan 1.12.0 is running")
  await until(() => document.querySelector('[aria-expanded="false"]'), "the closed list")
  expect(document.body.textContent).not.toContain(t("settings.system.memory.title"))
})

test("a warning the owner can do nothing about stays in its closed list", async () => {
  page = openPage(System, checks({ id: "dma-heap", status: "warn", detail: "no heap" }), { settings })
  await says("Popcan 1.12.0 is running")
  await until(() => document.querySelector('[aria-expanded="false"]'), "the closed list")
  expect(document.body.textContent).not.toContain(t("settings.system.memory.title"))
})

test("after erasing the page about an empty Popcan comes, and a refusal changes nothing", async () => {
  let refuse = true
  page = openPage(Emptied, {
    "GET /api/v1/storage": usage,
    "GET /api/v1/tunnel": { state: "off", tokenUrl: "" },
    "POST /api/v1/system/reset": () => (refuse ? new Refusal(409, { code: "tunnel" }) : undefined),
  })
  noteText("home", "book a table")
  await click(await there("Erase"))
  await type(await field("Type erase to go on"), "erase")
  await click(control("Erase everything")!)
  await until(() => page?.asked.length === 1, "refused")
  await until(() => control("Erase everything")?.hasAttribute("disabled") === false, "ready again")
  expect(hasOpenText()).toBe(true)
  refuse = false
  await click(control("Erase everything")!)
  await says("the page about nothing left")
  expect(hasOpenText()).toBe(false)
  expect(page.asked.at(-1)).toEqual({ method: "POST", path: "/api/v1/system/reset", body: { confirm: "reset" } })
})

test("the last backup of Popcan stands on the page of the system and before everything is erased", async () => {
  const last = ownBackup({ finished: at(5, 18) })
  const own = { "GET /api/v1/backups-own/status": { count: 1, last } }
  page = openPage(System, { ...system, ...own }, { settings })
  await says("Last one ")
  page.close()
  page = openPage(Storage, { ...system, ...own, "GET /api/v1/tunnel": {} }, { settings })
  await click(await there(t("settings.danger.reset.button")))
  await says("Your last backup is from")
  await says(t("settings.erase.stays.backups"))
})
