import { afterEach, expect, test } from "bun:test"
import { t } from "../../i18n"
import { click, settle, until } from "../../testing/dom"
import { main, SEEN, server } from "../../testing/machines"
import { mainJob, mainState, mainTarget } from "../../testing/main-move"
import { control, openPage, Refusal, says, there } from "../../testing/settings-page"
import { useFailure } from "../../lib/act"
import type { MachineMainMoveState } from "../../api/api.gen"
import { MoveMain, Servers } from "."

let page: ReturnType<typeof openPage> | undefined

afterEach(() => {
  page?.close()
  page = undefined
})

const API = "/api/v1/main-server/move"
const LIST = { "GET /api/v1/machines": [main(), server()] }
const SESSION = { "GET /api/v1/session": { hasOwner: true, hasPassword: true, signedIn: true, passkeys: 1 } }
const box = () => document.querySelector("[role=alertdialog]")
const sent = () => page!.asked.map((a) => `${a.method} ${a.path.replace(API, "")}`)
const text = () => document.body.textContent ?? ""

const before = (over: Partial<NonNullable<MachineMainMoveState["before"]>> = {}) => ({
  machine: "m_old",
  name: "Frankfurt",
  way: "move" as const,
  since: SEEN,
  back: true,
  keeps: true,
  clearAt: SEEN + 7 * 86_400,
  heard: true,
  ...over,
})

test("what stops, for how long and what is left to do is said before the start", async () => {
  let state = mainState()
  page = openPage(MoveMain, {
    ...LIST,
    ...SESSION,
    [`GET ${API}`]: () => state,
    [`POST ${API}`]: () => {
      state = mainState({ job: mainJob({ step: "check" }) })
      return state.job
    },
  })
  await there(t("machines.main.do"))
  expect(text()).toContain("about 40 seconds")
  expect(text()).toContain("attic.example.com")
  expect(text()).toContain(t("machines.main.stops.calls"))
  expect(text()).toContain(t("machines.main.todo.passkeys.text"))
  expect(text()).not.toContain(t("machines.main.todo.git.label"))
  expect(document.querySelector('a[href="/backups"]')).not.toBeNull()
  expect(text()).not.toContain(t("machines.main.password.title"))
  await click(control(t("machines.main.keep.label"))!)
  await says(t("machines.main.keep.off"))
  await click(control(t("machines.main.do"))!)
  await says("Popcan moves to Attic")
  expect(page.asked.map((a) => a.body)).toEqual([{ machine: "m_attic", keep: false }])
})

test("an owner with passkeys only is told to set a password when the address changes", async () => {
  page = openPage(MoveMain, {
    ...LIST,
    "GET /api/v1/session": { hasOwner: true, hasPassword: false, signedIn: true, passkeys: 1 },
    [`GET ${API}`]: mainState(),
  })
  await says(t("machines.main.password.title"))
})

test("nothing is said about passkeys when the address goes along", async () => {
  let asked = false
  page = openPage(MoveMain, {
    ...LIST,
    "GET /api/v1/session": () => {
      asked = true
      return { hasOwner: true, hasPassword: false, signedIn: true, passkeys: 1 }
    },
    [`GET ${API}`]: mainState({ targets: [mainTarget({ same: true })] }),
  })
  await there(t("machines.main.do"))
  expect(text()).toContain("Stays attic.example.com")
  expect(text()).not.toContain(t("machines.main.todo.passkeys.label"))
  await settle()
  expect(asked).toBe(false)
  expect(text()).toContain(t("machines.main.todo.calls.label"))
})

test("a server that cannot take Popcan is not picked, and says why", async () => {
  page = openPage(MoveMain, {
    ...LIST,
    [`GET ${API}`]: mainState({ targets: [mainTarget({ problems: [{ code: "away", hard: true }] })] }),
  })
  await says(t("machines.main.none"))
  expect(text()).toContain(t("machines.problem.away"))
  expect(control(t("machines.main.do"))).toBeUndefined()
  expect(control(t("machines.list.add"))).toBeDefined()
})

test("a move is stopped after a question, and not once the other server has the role", async () => {
  let job = mainJob()
  page = openPage(MoveMain, {
    ...LIST,
    [`GET ${API}`]: () => mainState({ job }),
    [`POST ${API}/stop`]: () => {
      job = mainJob({ step: "follow" })
      return new Refusal(409, { code: "way", detail: "raw" })
    },
  })
  await click(await there(t("machines.phone.move.stop.do")))
  await until(box, "the question")
  expect(sent()).toEqual([])
  await click(control(t("machines.phone.move.stop.do"), box()!)!)
  await until(() => sent().length === 1, "the order")
  await says(t("machines.main.workingNew"))
  expect(control(t("machines.phone.move.stop.do"))).toBeUndefined()
})

test("while the setting of the move is busy a refusal is in plain words", async () => {
  page = openPage(
    (props) => (
      <>
        <MoveMain {...props} />
        <p>{useFailure()?.text}</p>
      </>
    ),
    {
      ...LIST,
      ...SESSION,
      [`GET ${API}`]: mainState(),
      [`POST ${API}`]: new Refusal(409, { code: "main-moves", detail: "raw" }),
    },
  )
  await click(await there(t("machines.main.do")))
  await says(t("machines.error.moves"))
  expect(text()).not.toContain("raw")
})

test("after the move the old copy goes only after a question, and the way back is asked too", async () => {
  let kept = true
  page = openPage(MoveMain, {
    ...LIST,
    [`GET ${API}`]: () =>
      mainState({
        job: mainJob({ status: "done", step: "follow" }),
        before: before(kept ? {} : { keeps: false, clearAt: 0 }),
      }),
    [`POST ${API}/clear`]: () => {
      kept = false
    },
    [`POST ${API}/back`]: () => mainJob(),
  })
  await says("Popcan runs on Living room")
  expect(text()).toContain("Frankfurt still holds a copy of your Stash")
  expect(text()).toContain("Dec 12")
  expect(document.querySelector('a[href="/settings/account"]')?.textContent).toContain("Make new passkeys")
  await click(control("Go back to Frankfurt")!)
  await click(await until(() => box() && control(t("machines.main.back.confirm"), box()!), "the question"))
  await until(() => sent().includes("POST /back"), "back")
  await until(() => !box(), "the question is closed")
  await click(await there(t("machines.main.copy.do")))
  await click(await until(() => box() && control(t("machines.main.copy.confirm"), box()!), "the question"))
  await says("Before you give Frankfurt away")
  expect(control(t("machines.main.do"))).toBeDefined()
  expect(sent()).toEqual(["POST /back", "POST /clear"])
})

test("a copy whose day has passed goes with the next good backup", async () => {
  page = openPage(MoveMain, {
    ...LIST,
    [`GET ${API}`]: mainState({ before: before({ clearAt: SEEN - 86_400 }) }),
  })
  await says(t("machines.main.copy.saved"))
})

test("a move that was undone says why, and Popcan can be moved again", async () => {
  page = openPage(MoveMain, {
    ...LIST,
    ...SESSION,
    [`GET ${API}`]: mainState({ job: mainJob({ status: "back", code: "root", ended: SEEN }) }),
  })
  await says("Popcan is still on Living room")
  expect(text()).toContain(t("machines.main.why.root"))
  expect(control(t("machines.main.do"))).toBeDefined()
})

test("the list of servers leads to a move that runs", async () => {
  page = openPage(Servers, { ...LIST, [`GET ${API}`]: mainState({ job: mainJob({ step: "last" }) }) })
  await says("Popcan moves to Attic")
  expect(text()).toContain(t("machines.main.workingOff"))
})
