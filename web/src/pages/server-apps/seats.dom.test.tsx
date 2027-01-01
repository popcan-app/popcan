import { afterEach, expect, mock, test } from "bun:test"
import { serverAppsRemove, type DiskRoom, type ServerAppCheck, type ServerAppPlace } from "../../api/api.gen"
import { button, byText, click, mount, type Mounted, until } from "../../testing/dom"
import { holding, named, openPage, restore, serve } from "../../testing/page"
import { severalDisks } from "../../testing/rooms"
import { check, detail, job, offered, plan, serverApp } from "../../testing/server-apps"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { default: Apps } = await import("../apps")
const { installNow } = await import("./install")
const { doable } = await import("./model")
const { seatOf } = await import("./seats")
const { RemoveDialog } = await import("./remove")

let page: Mounted | undefined
afterEach(async () => {
  page?.unmount()
  page = undefined
  serve({ "DELETE /server-apps/none": {} })
  await serverAppsRemove({ app: "none" })
  restore()
})

const QUESTION = "Which disk should it use?"
const { seats, seatsOfTwo, app: away } = severalDisks()
const BIG = seats[1]!.disk
const setting = (key: string, value: string) => ({ key, value, kind: "string", group: "x", isSet: true })
const settings = [setting("serverapps.enabled", "true"), setting("server.appsOrigin", "https://apps.example.org")]
const text = () => document.body.textContent ?? ""
const says = (what: string) => until(() => text().includes(what), what)
const radio = (name: string) => until(() => holding(name, '[role="radio"]'), name)
const place = (machine: string, name: string, main: boolean): ServerAppPlace => ({
  machine,
  name,
  main,
  problems: [],
  room: { disk: 2 ** 36, memory: 2 ** 32 },
})

async function offer(more: Partial<ServerAppCheck>, over: Parameters<typeof serve>[0] = {}) {
  const answer = check({ app: "album", title: "Album", checked: "checked", ...more })
  const sent = serve({
    "/settings": settings,
    "/server-shelf/album": offered(),
    "POST /server-apps/check": answer,
    "PUT /server-apps/album/draft": answer,
    "POST /server-apps/album/apply": { asks: false, job: job() },
    "/server-apps/album": detail({ id: "album", title: "Album" }),
    ...over,
  })
  page = await openPage("/apps/server/shop/album", Apps)
  return sent
}
const sentTo = (sent: Awaited<ReturnType<typeof offer>>) =>
  until(() => sent.find((s) => s.path.endsWith("/apply")), "the start")

test("with one disk nobody is asked and nothing is sent about it", async () => {
  const sent = await offer({})
  await click(await button("Install"))
  expect((await sentTo(sent)).body).toEqual({ plan: "h1" })
  expect(text()).not.toContain(QUESTION)
  expect(text()).not.toContain("Main disk")
})

test("with several disks the owner sees the room of each and why one cannot be taken", async () => {
  const sent = await offer({ seats })
  await says(QUESTION)
  for (const [name, hint, open] of [
    ["Main disk", "61 GB of 250 GB free", true],
    ["Big", "3.1 TB of 4 TB free · Meant for large files", true],
    ["Films", "Not connected", false],
    ["Old", "Should be replaced soon · Almost full", true],
    ["Full", "Too full for anything new", false],
  ] as const) {
    const r = await radio(name)
    expect([name, r.textContent?.includes(hint), !r.hasAttribute("disabled")]).toEqual([name, true, open])
  }
  expect((await radio("Main disk")).getAttribute("aria-checked")).toBe("true")
  await click(await radio("Big"))
  await click(await button("Install"))
  expect((await sentTo(sent)).body).toEqual({ plan: "h1", seat: BIG })
})

test("the suggested disk is sent without a press, and the main one is not named", async () => {
  const sent = await offer({ seats })
  await says(QUESTION)
  await click(await button("Install"))
  expect((await sentTo(sent)).body).toEqual({ plan: "h1" })
})

test("while no disk can be taken the app is not installed", async () => {
  await offer({ seats: seats.map((r): DiskRoom => ({ ...r, why: "full" })) })
  await says("None of these disks can be used right now.")
  expect(byText("button", "Install")?.hasAttribute("disabled")).toBe(true)
})

test("the disks are those of the chosen server", async () => {
  const places = [place("m_home", "Home", true), place("m_attic", "Attic", false), place("m_shed", "Shed", false)]
  const sent = await offer({ places, seats: [...seatsOfTwo, { machine: "m_shed", disk: "", size: 9, free: 5 }] })
  await says(QUESTION)
  await click(await radio("Big"))
  expect(holding("Attic disk", '[role="radio"]')).toBeUndefined()
  await click(await radio("Shed"))
  await until(() => !text().includes(QUESTION), "no question for a server with one disk")
  await click(await radio("Attic"))
  await click(await radio("Attic disk"))
  await click(await button("Install"))
  expect((await sentTo(sent)).body).toEqual({ plan: "h1", machine: "m_attic", seat: seatsOfTwo[3]!.disk })
})

test("a disk that cannot be taken is not chosen, although it was", () => {
  expect(seatOf(seats, undefined, seats[2]!.disk).seat).toBe("")
  expect(seatOf(seats, undefined, BIG).seat).toBe(BIG)
  expect(seatOf(undefined, undefined)).toEqual({ rooms: [], seat: "" })
  expect(seatOf([seats[0]!], undefined)).toEqual({ rooms: [], seat: "" })
})

test("an app is not installed straight from the list while there is a disk to choose", async () => {
  const sent = serve({ "/server-shelf/album": offered(), "POST /server-apps/check": check({ app: "album", seats }) })
  expect(await installNow("album")).toBe(false)
  expect(sent.map((s) => s.path)).toEqual(["/server-apps/check"])
})

test("the plan of a file asks for the disk too", async () => {
  const sent = serve({
    "/settings": settings,
    "/server-apps/notes": detail({ state: "draft", plan: "", asks: true, draft: plan(), address: "" }),
    "POST /server-apps/check": check({ seats }),
    "PUT /server-apps/notes/draft": check(),
    "POST /server-apps/notes/apply": { asks: false, job: job() },
  })
  page = await openPage("/apps/server/app/notes/change", Apps)
  await says(QUESTION)
  expect(text()).not.toContain("Free on the disk")
  await click(await radio("Big"))
  await click(await button("Install"))
  expect((await sentTo(sent)).body).toEqual({ plan: "h1", seat: BIG })
})

test("the plan of a file waits while no disk can be taken", async () => {
  serve({
    "/settings": settings,
    "/server-apps/notes": detail({ state: "draft", plan: "", asks: true, draft: plan(), address: "" }),
    "POST /server-apps/check": check({ seats: seats.map((r): DiskRoom => ({ ...r, why: "full" })) }),
    "PUT /server-apps/notes/draft": check(),
  })
  page = await openPage("/apps/server/app/notes/change", Apps)
  await says("None of these disks can be used right now.")
  expect(byText("button", "Install")?.hasAttribute("disabled")).toBe(true)
})

test("a removed app that comes back may choose its disk", async () => {
  const sent = serve({
    "/settings": settings,
    "/server-apps/notes": detail({ state: "removed", draft: plan(), address: "", seats }),
    "POST /server-apps/notes/apply": { asks: false, job: job() },
  })
  page = await openPage("/apps/server/app/notes/change", Apps)
  await click(await radio("Big"))
  await click(await button("Bring it back"))
  expect((await sentTo(sent)).body).toEqual({ plan: "h1", again: true, seat: BIG })
})

test("the list says that the disk of an app is not connected", async () => {
  serve({ "/settings": settings, "/server-apps": [away, serverApp()] })
  page = await openPage("/apps/server/mine", Apps)
  await says("Its disk is not connected")
  expect(named("Open Jellyfin", "a")).toBeUndefined()
  expect(named("Open Notes", "a")).toBeDefined()
})

for (const [state, words, other] of [
  ["failing", "Once it is back, Jellyfin starts by itself.", "you can start"],
  ["stopped", "Once it is back, you can start Jellyfin again.", "starts by itself"],
] as const)
  test(`the page of an app says what to do about its disk: ${state}`, async () => {
    serve({ "/settings": settings, "/server-apps/jellyfin": detail({ ...away, state }) })
    page = await openPage("/apps/server/app/jellyfin", Apps)
    await says("The disk “Films” is not connected")
    await says(words)
    await says("On this server, disk “Films”")
    expect(text()).not.toContain(other)
    expect(byText("button", /^Start/)).toBeUndefined()
    await click(await button("Show the disk"))
    expect(location.pathname).toBe(`/settings/system/disk/${away.seat}`)
  })

test("a disk that is there and cannot be used is not called unplugged", async () => {
  serve({ "/settings": settings, "/server-apps/jellyfin": detail({ ...away, state: "stopped", code: "disk-trouble" }) })
  page = await openPage("/apps/server/app/jellyfin", Apps)
  await says("cannot be used right now")
  await says("Open the page of the disk to see what to do.")
  expect(text()).not.toContain("not connected")
  expect(text()).not.toContain("Check the cable")
})

test("an app whose files are gone from its disk names the disk and offers a copy", async () => {
  serve({ "/settings": settings, "/server-apps/jellyfin": detail({ ...away, state: "stopped", code: "no-data" }) })
  page = await openPage("/apps/server/app/jellyfin", Apps)
  await says(`The disk “${away.seatName}” is connected, but the files of this app are not on it any more.`)
  expect(byText("button", "Start")).toBeUndefined()
})

test("without its disk an app can only be stopped", () => {
  const a = { ...away, plan: "h0", job: undefined }
  expect(doable(a)).toEqual({ start: false, again: false, stop: true, restart: false })
  expect(doable({ ...a, code: "" }).start).toBe(true)
})

test("the data of an app is not deleted while its disk is away", async () => {
  const sent = serve({ "/settings": settings, "DELETE /server-apps/jellyfin": {} })
  page = mount(<RemoveDialog detail={detail({ ...away })} reload={() => undefined} onClose={() => undefined} />)
  await says("Not possible while its disk cannot be used.")
  expect((await radio("Delete it for good")).hasAttribute("disabled")).toBe(true)
  expect((await radio("Leave its data here")).getAttribute("aria-checked")).toBe("true")
  await click(await button("Remove"))
  await until(() => sent.length > 0, "the removal")
  expect(sent[0]?.path).toBe("/server-apps/jellyfin")
})
