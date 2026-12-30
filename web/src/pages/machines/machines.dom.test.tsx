import { afterEach, expect, test } from "bun:test"
import { t } from "../../i18n"
import { click, until } from "../../testing/dom"
import { useFailure } from "../../lib/act"
import { detail, main, SEEN, server } from "../../testing/machines"
import { control, field, openPage, Refusal, says, there, type } from "../../testing/settings-page"
import { AddServer, Checks, Lost, OneServer, RemoveServer, Servers } from "."

let lost: string | null | undefined
const leaving = (_: unknown, query: URLSearchParams) => {
  lost = query.get("lost")
  return server({ state: "leaving" })
}

let page: ReturnType<typeof openPage> | undefined

afterEach(() => {
  page?.close()
  page = undefined
  lost = undefined
})

const API = "/api/v1/machines"
const ONE = `${API}/m_attic`
const sent = (method: string) => page!.asked.filter((a) => a.method === method)
const box = () => document.querySelector("[role=alertdialog], [role=dialog]")

test("the list names every server and opens its page", async () => {
  page = openPage(Servers, { [`GET ${API}`]: [main(), server({ state: "away" })] })
  await says("Attic is away")
  const row = await until(() => document.querySelector('a[href="/settings/servers/one/m_attic"]'), "the row")
  expect(row.textContent).toContain(t("machines.state.away"))
  expect(control(t("machines.list.add"))).toBeDefined()
})

test("a server that is away shows what was known last and what waits", async () => {
  page = openPage(
    OneServer,
    {
      [`GET ${ONE}`]: detail({ state: "away", way: "none", apps: [{ id: "a1", title: "Immich" }] }),
      [`GET ${ONE}/uses`]: [
        { kind: "exit", id: "com.example.rail", title: "RailGo" },
        { kind: "task", id: "run_1", title: "Order" },
      ],
    },
    { item: "m_attic" },
  )
  await says("Attic is away")
  await says(t("machines.one.room.old", { when: "today, 13:52" }))
  await says(t("machines.one.needs.offline"))
  await says(t("machines.one.needs.waits"))
  expect(document.querySelector('a[href="/settings/servers/lost/m_attic"]')).not.toBeNull()
  expect(document.querySelector('a[href="/settings/servers/remove/m_attic"]')).toBeNull()
})

test("going out through a server is asked before it is on, and names the apps that lose it", async () => {
  let exit = false
  page = openPage(
    OneServer,
    {
      [`GET ${ONE}`]: () => detail({ exit }),
      [`GET ${ONE}/uses`]: [{ kind: "exit", id: "com.example.rail", title: "RailGo" }],
      [`PUT ${ONE}/exit`]: () => {
        exit = !exit
        return server({ exit })
      },
    },
    { item: "m_attic" },
  )
  await click(await there(t("machines.exit.label")))
  await until(box, "the question")
  expect(sent("PUT")).toEqual([])
  await click(control(t("machines.exit.ask.confirm"), box()!)!)
  await until(() => sent("PUT").length === 1, "it is on")
  expect(sent("PUT")[0]?.body).toEqual({ on: true })
  await says(t("machines.exit.on"))
  await click(control(t("machines.exit.label"))!)
  await until(() => box()?.textContent?.includes("RailGo then has no internet"), "the app is named")
  await click(control(t("machines.exit.stop.confirm"), box()!)!)
  await until(() => sent("PUT").length === 2, "it is off")
  expect(sent("PUT")[1]?.body).toEqual({ on: false })
})

test("the server of the phone has no switch for its internet", async () => {
  page = openPage(OneServer, { [`GET ${ONE}`]: detail({ phone: true }) }, { item: "m_attic" })
  await says(t("machines.exit.phone"))
  expect(document.querySelector("[role=switch]")).toBeNull()
})

test("a server is renamed", async () => {
  page = openPage(
    OneServer,
    { [`GET ${ONE}`]: detail(), [`PATCH ${ONE}`]: server({ name: "Cellar" }) },
    { item: "m_attic" },
  )
  await click(await there(t("machines.one.name.dialog")))
  await type(await field(t("machines.one.name.label")), " Cellar ")
  await click(control(t("common.action.save"), box()!)!)
  await until(() => sent("PATCH").length === 1, "the name")
  expect(sent("PATCH")[0]?.body).toEqual({ name: "Cellar" })
  await until(() => !box(), "the page")
})

test("a server that is gone says so", async () => {
  page = openPage(OneServer, { [`GET ${ONE}`]: new Refusal(404) }, { item: "m_attic" })
  await says(t("machines.one.gone.title"))
})

test("a blocked connection says which port to allow", async () => {
  page = openPage(
    Checks,
    {
      [`GET ${ONE}`]: detail({
        way: "panel",
        speed: 6_000_000,
        checks: [{ id: "line", status: "warn", detail: "slow" }],
        problems: [{ code: "line", hard: false }],
      }),
      [`POST ${ONE}/check`]: detail(),
    },
    { item: "m_attic" },
  )
  await says("UDP, port 20001")
  await says("6 Mbit/s")
  await says(t("machines.checks.state.careful"))
  await click(control(t("machines.checks.again"))!)
  await until(() => sent("POST").length === 1, "the check")
})

const code = { id: "c1", command: "popcan-join https://lab.example.net K7M2", expiresAt: SEEN + 900 }

async function toCommand() {
  await click(await there(`${t("machines.add.own.label")}${t("machines.add.own.about")}`))
  await click(await there(t("machines.add.next")))
}

function Add() {
  const again = useFailure()?.again
  return (
    <>
      <AddServer />
      {again && (
        <button type="button" onClick={again}>
          signed in again
        </button>
      )}
    </>
  )
}

const openAdd = (answers: Parameters<typeof openPage>[1]) => openPage(Add, answers, { narrow: true })

test("a server is added: the command, the wait, the name", async () => {
  let state: object = { id: "c1", state: "open", expiresAt: code.expiresAt }
  page = openAdd({
    "POST /api/v1/machine-codes": code,
    "GET /api/v1/machine-codes/c1": () => state,
    [`GET ${ONE}`]: detail({ problems: [{ code: "binder", hard: true }] }),
    [`PATCH ${ONE}`]: server(),
  })
  await toCommand()
  await says(code.command)
  await says("setup.sh --helper")
  state = { ...state, state: "used", machine: server({ from: "203.0.113.40", name: "alpine" }) }
  await says(t("machines.add.joined.title"))
  await says("203.0.113.40")
  await says(t("machines.problem.binder"))
  await type(await field(t("machines.add.joined.name")), "Attic")
  await click(control(t("common.action.done"))!)
  await until(() => sent("PATCH").length === 1, "the name")
  expect(sent("PATCH")[0]?.body).toEqual({ name: "Attic" })
}, 15_000)

test("a server that is not the owner's is thrown out at once", async () => {
  page = openAdd({
    "POST /api/v1/machine-codes": code,
    "GET /api/v1/machine-codes/c1": { id: "c1", state: "used", expiresAt: code.expiresAt, machine: server() },
    [`GET ${ONE}`]: detail(),
    [`DELETE ${ONE}`]: leaving,
  })
  await toCommand()
  await click(await there(t("machines.add.joined.notYours")))
  await says(t("machines.add.out.title"))
  expect(lost).toBe("true")
})

test("a new command drops the one before", async () => {
  page = openAdd({
    "POST /api/v1/machine-codes": code,
    "GET /api/v1/machine-codes/c1": { id: "c1", state: "open", expiresAt: code.expiresAt },
    "DELETE /api/v1/machine-codes/c1": undefined,
  })
  await toCommand()
  await click(await there(t("machines.add.go.message")))
  await says(t("machines.help.stranger.label"))
  await click(control(t("machines.add.again"))!)
  await until(() => sent("POST").length === 2, "the next one")
  expect(sent("DELETE").length).toBe(1)
  await says(t("machines.add.go.own"))
})

test("a new command is made although the one before is gone already", async () => {
  let gone = false
  page = openAdd({
    "POST /api/v1/machine-codes": code,
    "GET /api/v1/machine-codes/c1": () =>
      gone ? new Refusal(404) : { id: "c1", state: "open", expiresAt: code.expiresAt },
    "DELETE /api/v1/machine-codes/c1": () => {
      gone = true
      return new Refusal(404)
    },
  })
  await toCommand()
  await click(await there(t("machines.add.go.message")))
  await click(await there(t("machines.add.again")))
  await says(t("machines.add.go.own"))
  expect(sent("DELETE").length).toBe(1)
})

test("a server that joined just before the command was dropped is shown", async () => {
  let used = false
  page = openAdd({
    "POST /api/v1/machine-codes": code,
    "GET /api/v1/machine-codes/c1": () =>
      used
        ? {
            id: "c1",
            state: "used",
            expiresAt: code.expiresAt,
            machine: server(),
          }
        : { id: "c1", state: "open", expiresAt: code.expiresAt },
    "DELETE /api/v1/machine-codes/c1": () => {
      used = true
      return new Refusal(404)
    },
    [`GET ${ONE}`]: detail(),
  })
  await toCommand()
  await click(await there(t("machines.add.go.message")))
  await click(await there(t("machines.add.again")))
  await says(t("machines.add.joined.title"))
}, 15_000)

test("a command the server no longer knows has run out", async () => {
  page = openAdd({ "POST /api/v1/machine-codes": code })
  await toCommand()
  await says(t("machines.add.expired.title"))
})

test("a server is out also when the owner had to sign in again for it", async () => {
  let asked = 0
  page = openAdd({
    "POST /api/v1/machine-codes": code,
    "GET /api/v1/machine-codes/c1": {
      id: "c1",
      state: "used",
      expiresAt: code.expiresAt,
      machine: server(),
    },
    [`GET ${ONE}`]: detail(),
    [`DELETE ${ONE}`]: () => (++asked === 1 ? new Refusal(428) : server({ state: "leaving" })),
  })
  await toCommand()
  await click(await there(t("machines.add.joined.notYours")))
  await click(await there("signed in again"))
  await says(t("machines.add.out.title"))
})

test("a command that ran out can be made again", async () => {
  page = openAdd({
    "POST /api/v1/machine-codes": code,
    "GET /api/v1/machine-codes/c1": { id: "c1", state: "expired", expiresAt: code.expiresAt },
  })
  await toCommand()
  await says(t("machines.add.expired.title"))
})

test("a server with something on it cannot be removed, an empty one is asked about", async () => {
  page = openPage(
    RemoveServer,
    {
      [`GET ${ONE}`]: detail({ apps: [{ id: "a1", title: "Immich" }] }),
      [`GET ${ONE}/uses`]: [{ kind: "app", id: "a1", title: "Immich" }],
    },
    { item: "m_attic" },
  )
  await says(t("machines.remove.busy.title", { name: "Attic" }))
  expect(control(t("common.action.remove"))).toBeUndefined()
  expect(document.querySelector('a[href="/apps/server/app/a1"]')?.textContent).toContain("Immich")
  page.close()

  let state: "works" | "leaving" | undefined = "works"
  page = openPage(
    RemoveServer,
    {
      [`GET ${ONE}`]: () => (state ? detail({ state }) : new Refusal(404)),
      [`GET ${ONE}/uses`]: () => [
        { kind: "exit", id: "com.example.rail", title: "RailGo" },
        { kind: "kept", id: "phone" },
      ],
      "GET /api/v1/backups-places": { items: [{ id: "pl_1", kind: "machine", name: "Attic", machine: "m_attic" }] },
      [`DELETE ${ONE}`]: (_: unknown, query: URLSearchParams) => {
        state = "leaving"
        return leaving(_, query)
      },
    },
    { item: "m_attic" },
  )
  await until(() => control(t("common.action.remove"))?.hasAttribute("disabled") === false, "what uses it")
  await says(t("machines.remove.kept.text"))
  await says(t("machines.one.runs.phone"))
  await click(control(t("common.action.remove"))!)
  await until(() => box()?.textContent?.includes("RailGo then has no internet"), "the question")
  expect(box()?.textContent).toContain(t("machines.remove.ask.backups"))
  await click(control(t("common.action.remove"), box()!)!)
  await says(t("machines.one.leaving.title", { name: "Attic" }))
  expect(lost).toBeNull()
})

test("a lost server is removed without asking it", async () => {
  page = openPage(
    Lost,
    {
      [`GET ${ONE}`]: detail({ state: "away", phone: true, apps: [{ id: "a1", title: "Immich" }] }),
      [`DELETE ${ONE}`]: leaving,
    },
    { item: "m_attic" },
  )
  await says(t("machines.lost.title", { name: "Attic" }))
  await says("Immich")
  await click(control(t("machines.lost.confirm"))!)
  await says(t("machines.lost.done", { name: "Attic" }))
  await says(t("machines.lost.next.app"))
  expect(document.querySelector('a[href="/apps/server/app/a1"]')?.textContent).toContain("Immich")
  expect(document.querySelector('a[href="/phone/server"]')).not.toBeNull()
  expect(lost).toBe("true")
})

test("a Popcan that no other server can reach says what to do", async () => {
  page = openAdd({ "POST /api/v1/machine-codes": new Refusal(409, { code: "address" }) })
  await toCommand()
  await says(t("machines.add.address.title"))
})
