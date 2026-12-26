import { expect, test } from "bun:test"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { detail, main, SEEN, server } from "../../testing/machines"
import {
  checksHead,
  goingOut,
  listHead,
  minutesLeft,
  oneHead,
  problemText,
  rowText,
  runsText,
  said,
  shownState,
  speedText,
  standing,
} from "./model"
import { nameFits } from "./name"

const NOW = new Date(2026, 11, 5, 15, 0).getTime()
const apps = (n: number) => Array.from({ length: n }, (_, i) => ({ id: `a${i}`, title: `App ${i}` }))

test("the list begins with what matters most", () => {
  expect(listHead([main()]).title).toBe("Everything runs on this server")
  expect(listHead([main(), server()]).title).toBe("Your servers")
  const away = server({ state: "away" })
  expect(listHead([main({ tight: ["disk"] }), away])).toMatchObject({ title: "Attic is away", status: "error" })
  expect(listHead([away, server({ state: "away", name: "Cellar" })]).title).toBe("2 servers are away")
  expect(listHead([main({ tight: ["memory"] }), server()])).toMatchObject({
    title: "Living room is short of room",
    status: "warn",
  })
})

test("a row says what runs there and what is wrong", () => {
  expect(runsText(main({ apps: apps(4) }))).toBe("Popcan, your phone, and 4 apps")
  expect(runsText(server({ apps: apps(2) }))).toBe("App 0 and App 1")
  expect(runsText(server({ phone: true }))).toBe("Your phone")
  expect(runsText(server({ apps: apps(3) }))).toBe("3 apps")
  expect(runsText(server())).toBe(t("machines.row.empty"))
  expect(runsText(server({ exit: true }))).toBe(t("machines.row.exit"))
  expect(rowText(server({ state: "away", apps: apps(1) }), NOW)).toBe("App 0. Not seen since today, 13:52.")
  expect(rowText(server({ tight: ["disk"] }), NOW)).toContain(t("machines.row.disk"))
  expect(shownState(server({ state: "away", tight: ["disk"] }))).toBe("away")
})

test("the page of a server says its state in one sentence", () => {
  expect(oneHead(server(), NOW)).toMatchObject({ title: "Attic works", status: "ok" })
  expect(oneHead(server({ way: "panel" }), NOW)).toMatchObject({ title: "Attic works, but slowly", status: "warn" })
  expect(oneHead(server({ state: "away", way: "none" }), NOW).text).toContain("today, 13:52")
  expect(oneHead(server({ state: "outdated" }), NOW).title).toBe("Attic needs an update")
  expect(oneHead(main(), NOW).title).toBe(t("machines.one.main.title"))
})

test("the checks say what blocks the direct connection and what never came", () => {
  expect(checksHead(detail(), NOW)).toMatchObject({ title: t("machines.checks.good.title"), status: "ok" })
  expect(checksHead(detail({ way: "panel" }), NOW).title).toBe(t("machines.checks.slow.title"))
  expect(checksHead(detail({ checkedAt: 0 }), NOW).text).toBe(t("machines.checks.never"))
  expect(checksHead(detail({ checks: [{ id: "line", status: "warn" }] }), NOW).status).toBe("warn")
  expect(checksHead(detail({ state: "away", checkedAt: 0 }), NOW).text).toBe(t("machines.checks.none"))
  expect(speedText(940_000_000)).toBe("940 Mbit/s")
  expect(speedText(6_240_000)).toBe("6.2 Mbit/s")
})

test("a problem names its sizes when they are known", () => {
  expect(problemText({ code: "memory", hard: true, need: 8 * 2 ** 30, have: 4 * 2 ** 30 })).toBe(
    "Your phone needs 8.0 GB of memory, and there is 4.0 GB",
  )
  expect(problemText({ code: "memory", hard: true })).toBe(t("machines.problem.memoryShort"))
  expect(problemText({ code: "binder", hard: true })).toBe(t("machines.problem.binder"))
  expect(problemText({ code: "move", hard: true })).toBe(t("machines.problem.move"))
})

test("what stands on a server and what only goes out through it are two things", () => {
  const uses = [
    { kind: "phone", id: "phone" },
    { kind: "app", id: "a1", title: "Immich" },
    { kind: "exit", id: "com.example.rail", title: "RailGo" },
    { kind: "routed", id: "com.example.rail", title: "RailGo" },
    { kind: "task", id: "run_1" },
  ] as const
  expect(standing(uses).map((u) => u.kind)).toEqual(["phone", "app"])
  expect(goingOut(uses)).toEqual(["RailGo"])
})

test("minutes left are never too few and end at zero", () => {
  expect(minutesLeft(SEEN + 61, SEEN * 1000)).toBe(2)
  expect(minutesLeft(SEEN - 5, SEEN * 1000)).toBe(0)
})

test("a name has a letter or a number and at most 40 characters", () => {
  for (const good of ["Attic", "7", "a".repeat(40)]) expect(nameFits(good)).toBe(true)
  for (const bad of ["", "  ", "--", "a".repeat(41)]) expect(nameFits(bad)).toBe(false)
})

const refuse = (status: number, body: object) =>
  said(() => Promise.reject(new ApiError(status, "no", [], body))).catch((e: unknown) => e)

test("a refusal is said in plain words, and a sign-in that is too old stays one", async () => {
  expect(await refuse(409, { code: "used" })).toMatchObject({ message: t("machines.error.used") })
  expect(await refuse(409, { code: "moving" })).toMatchObject({ message: t("machines.error.moving") })
  expect(await refuse(409, { code: "kept" })).toMatchObject({ message: t("machines.error.kept") })
  expect(await refuse(428, { code: "reauth" })).toBeInstanceOf(ApiError)
  expect(await refuse(500, {})).toBeInstanceOf(ApiError)
})
