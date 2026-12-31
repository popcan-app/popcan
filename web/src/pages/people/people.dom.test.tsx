import { afterEach, expect, test } from "bun:test"
import type { Person } from "../../api/api.gen"
import { click, goTo, until } from "../../testing/dom"
import { control, field, openPage, Refusal, says, there, type } from "../../testing/settings-page"

const { AppPeople, Invite, OnePerson, People } = await import(".")

let page: ReturnType<typeof openPage> | undefined
afterEach(() => {
  page?.close()
  page = undefined
  goTo("/")
})

const app = (id: string, title: string) => ({ id, title, page: true, state: "running", address: "", since: 0 })
const APPS = [app("films", "Films"), app("notes", "Notes")]
const mara: Person = {
  id: "p1",
  name: "Mara",
  email: "mara@example.net",
  created: 1,
  invited: 0,
  passkeys: 1,
  since: 1_796_000_000,
  lastSeen: 1_796_000_000,
  apps: ["films"],
  logins: [],
}
const settings = { "serverapps.enabled": "true", "server.origin": "https://lab.example.net" }

function household(people: Person[]) {
  const state = { people }
  return {
    state,
    answers: {
      "GET /api/v1/people": () => state.people,
      "GET /api/v1/server-apps": () => APPS,
      "PUT /api/v1/people/p1/apps": (body: unknown) => {
        state.people = state.people.map((p) => ({ ...p, apps: (body as { apps: string[] }).apps }))
        return state.people[0]
      },
    } as Record<string, unknown>,
  }
}

test("the list says who may open what, and leads to each person and app", async () => {
  page = openPage(People, household([mara]).answers, { settings })
  await says("May open Films")
  expect(
    (await until(() => document.querySelector("a[href='/settings/people/one/p1']"), "Mara")).textContent,
  ).toContain("Mara")
  expect(document.querySelector("a[href='/settings/people/app/notes']")?.textContent).toContain("Only you")
  expect(document.body.textContent).not.toContain("Nobody can come in yet")
})

test("without an address for passkeys the page says that nobody can come in", async () => {
  page = openPage(People, household([]).answers, { settings: { ...settings, "server.origin": "http://192.0.2.1" } })
  await says("Nobody can come in yet")
  await says("Nobody but you")
})

test("an invitation needs a name, sends what was chosen and shows its link once", async () => {
  const h = household([])
  h.answers["POST /api/v1/people"] = () => ({ person: { ...mara, id: "p2", name: "Theo" }, token: "pci_x", expires: 2 })
  page = openPage(Invite, h.answers, { settings })
  await click(await there("Make the link"))
  await says("Type a name first.")
  expect(page.asked).toEqual([])
  await type(await field("Name"), " Theo ")
  await click(
    await until(
      () => [...document.querySelectorAll("label")].find((l) => l.textContent === "Notes")?.querySelector("button"),
      "Notes",
    ),
  )
  await click(await there("Make the link"))
  await says("The link for Theo is ready")
  expect(page.asked).toEqual([{ method: "POST", path: "/api/v1/people", body: { name: "Theo", apps: ["notes"] } }])
  expect(document.body.textContent).toContain("https://lab.example.net/invite#pci_x")
  await click(await there("Done"))
  await until(() => window.location.pathname === "/settings/people/one/p2", "the person")
  await until(() => !document.body.textContent?.includes("pci_x"), "the link is gone")
})

test("two switches pressed at once keep both changes", async () => {
  const h = household([{ ...mara, apps: [] }])
  page = openPage(OnePerson, h.answers, { settings, item: "p1" })
  await click(await there("Mara may open Films"))
  await click(await there("Mara may open Notes"))
  await until(() => page?.asked.length === 2, "both changes")
  expect(h.state.people[0]?.apps).toEqual(["films", "notes"])
})

test("a new link asks first, and Mara is signed out and removed only after a yes", async () => {
  const h = household([mara])
  h.answers["POST /api/v1/people/p1/invitation"] = () => ({ person: mara, token: "pci_y", expires: 2 })
  page = openPage(OnePerson, h.answers, { settings, item: "p1" })
  await click(await there("Make a new link"))
  await says("every passkey of Mara")
  expect(page.asked).toEqual([])
  await click(control("Make a new link", document.querySelector("[role=alertdialog]")!)!)
  await says("https://lab.example.net/invite#pci_y")
  await click(await there("Done"))
  await click(await there("Sign out everywhere"))
  await click(await there("Sign out"))
  await click(await there("Remove Mara"))
  await click(await there("Remove"))
  await until(() => window.location.pathname === "/settings/people", "the list")
  expect(page.asked.map((a) => `${a.method} ${a.path}`)).toEqual([
    "POST /api/v1/people/p1/invitation",
    "POST /api/v1/people/p1/sign-out",
    "DELETE /api/v1/people/p1",
  ])
})

test("a sign-in of an app is kept, and what goes wrong stays in the dialog", async () => {
  const h = household([mara])
  let broken = true
  h.answers["PUT /api/v1/people/p1/logins/films"] = () => (broken ? new Refusal(503, { detail: "Stash is away" }) : {})
  page = openPage(OnePerson, h.answers, { settings, item: "p1" })
  await click(await there("Add a sign-in for Films"))
  await type(await field("Name or email in Films"), "mara")
  await type(await field("Password in Films"), "hers alone")
  await click(await there("Save"))
  await says("Stash is away")
  broken = false
  await click(await there("Save"))
  await until(() => !document.querySelector("[role=dialog]"), "the dialog closes")
  expect(page.asked.at(-1)?.body).toEqual({ login: "mara", password: "hers alone" })
})

test("one app has a switch for each person", async () => {
  const h = household([mara])
  page = openPage(AppPeople, h.answers, { settings, item: "films" })
  await click(await there("Mara may open Films"))
  await until(() => h.state.people[0]?.apps.length === 0, "closed")
})

test("letting people into an app without accounts says what they get", async () => {
  const h = household([mara])
  const all = [
    { ...app("films", "Films"), pages: [{ service: "a", title: "A", path: "/open/films?page=a", up: true }] },
  ]
  h.answers["GET /api/v1/server-apps"] = () => all
  for (const [shared, text] of [
    [["Media"], "can change everything in it, and the files in Media."],
    [["."], "and the files in all shared folders."],
    [[], "can change everything in it."],
  ] as const) {
    h.answers["GET /api/v1/server-apps/films"] = () => ({ ...all[0], shared })
    page = openPage(AppPeople, h.answers, { settings, item: "films" })
    await says(text)
    page.close()
  }
  page = openPage(OnePerson, h.answers, { settings, item: "p1" })
  await says("It has no accounts of its own")
})
