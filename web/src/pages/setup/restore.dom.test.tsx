import { afterEach, expect, test } from "bun:test"
import type { ArrivalView } from "../../api/api.gen"
import { t } from "../../i18n"
import { button, byText, click, heading, mount, type, until, type Mounted } from "../../testing/dom"
import { Refusal, serve, type Route } from "../../testing/server"
import { upload } from "./upload"

const { Restore } = await import("./restore")

let app: Mounted | undefined
let stop: (() => void) | undefined

afterEach(() => {
  app?.unmount()
  app = undefined
  stop?.()
})

/** The same question asked twice within half a second is sent once, so each test has a link of its own. */
let links = 0
const EMPTY: ArrivalView = { state: "none", files: [], found: [], canRestart: true }
const KEY = "PCBK2-AAAAA"
const FOUND = [
  { id: "bk_2", made: 1_798_200_000, size: 4_000_000 },
  { id: "bk_1", made: 1_798_100_000, size: 3_000_000 },
]

/** A new server before its owner. What takes time there is over with the next question. */
function arrivals(over: Record<string, Route> = {}, start: Partial<ArrivalView> = {}) {
  let view: ArrivalView = { ...EMPTY, ...start }
  let next: ArrivalView | undefined
  const session = { hasOwner: false, hasPassword: false, signedIn: false, passkeys: 0 }
  const works = (state: ArrivalView["state"], then: Partial<ArrivalView>) => {
    const { error: _error, ...rest } = view
    view = { ...rest, state }
    next = { ...rest, ...then }
    return view
  }
  const base = "/session/setup/restore"
  const net = serve({
    [`POST ${base}`]: () => {
      const now = view
      view = next ?? view
      next = undefined
      return now
    },
    [`POST ${base}/file`]: () => works("unpacking", { state: "locked", from: "file" }),
    [`POST ${base}/look`]: () => ({ hostKey: "ssh-ed25519 AAAA", fingerprint: "SHA256:host" }),
    [`POST ${base}/place`]: () => works("looking", { state: "locked", from: "place" }),
    [`POST ${base}/key`]: (body) =>
      (body as { key: string }).key === KEY
        ? works("opening", { state: "found", found: FOUND, partly: true })
        : works("opening", { state: "locked", error: "key" }),
    [`POST ${base}/show`]: (body) => ({
      ...FOUND.find((b) => b.id === (body as { id: string }).id),
      owner: "Alex",
      address: "https://old.example",
      version: "2026.12.4",
      parts: ["database"],
      contents: [],
      needed: 5_000_000,
      free: 9_000_000_000,
      phone: { made: 1_798_200_000, size: 5_000_000_000, needed: 10_000_000_000 },
    }),
    [`POST ${base}/start`]: () => works("restoring", { state: "ready" }),
    [`POST ${base}/restart`]: () => {
      session.hasOwner = true
      return undefined
    },
    [`POST ${base}/stop`]: () => {
      view = { ...EMPTY }
      next = undefined
      return undefined
    },
    "GET /session": () => session,
    ...over,
  })
  stop = net.stop
  let done = 0
  const token = `link${++links}`
  app = mount(<Restore token={token} stage={null} end={null} onBack={() => undefined} onDone={() => done++} />)
  return { net, session, done: () => done }
}

const waits = { timeout: 10_000 }

test(
  "a backup on a NAS becomes this server, and nothing restarts before the old one is off",
  async () => {
    const a = arrivals()
    await heading("Where is your backup?")
    await click(document.querySelector("input[name=way][aria-label='In a place']")!)
    await click(await button("Continue"))
    await heading("Where is it?")
    await type("[name=host]", "nas.home")
    await type("[name=user]", "popcan")
    await type("[name=password]", "sample")
    await click(await button("Look there"))
    await heading("The key of the server")
    expect(a.net.sent("POST", "/session/setup/restore/place")).toEqual([])
    await click(await button("It is the same"))
    await heading("Your backup key")
    expect(a.net.sent("POST", "/session/setup/restore/place")).toEqual([
      {
        token: expect.stringMatching(/^link/),
        place: expect.objectContaining({
          kind: "sftp",
          host: "nas.home",
          password: "sample",
          hostKey: "ssh-ed25519 AAAA",
        }),
      },
    ])
    await type("[name=key]", "PCBK2-WRONG")
    await click(await button("Open the backup"))
    await until(() => byText("[data-slot=field-error]", /This key does not open this backup/), "wrong key")
    await type("[name=key]", KEY)
    await click(await button("Open the backup"))
    await heading("Which day?")
    expect(document.body.textContent).toContain("Some backups there are damaged")
    await click(await button("Continue"))
    await heading("Is this the one?")
    expect(document.body.textContent).toContain("Alex")
    expect(a.net.sent("POST", "/session/setup/restore/start")).toEqual([])
    await click(document.querySelector("input[name=phone]")!)
    await click(await button("Restore"))
    expect(a.net.sent("POST", "/session/setup/restore/start")).toEqual([
      { token: expect.stringMatching(/^link/), id: "bk_2", phone: false },
    ])
    await heading("Is the old server off?")
    expect(a.net.sent("POST", "/session/setup/restore/restart")).toEqual([])
    await click(await button("It is off, restart"))
    await heading("Your Popcan is here")
    expect(document.body.textContent).toContain("https://old.example still leads to the old one.")
    await click(await button("Sign in"))
    expect(a.done()).toBe(1)
  },
  waits,
)

test(
  "backups on a disk of the old server are found by choosing the disk",
  async () => {
    let items: unknown[] = []
    const a = arrivals({ "POST /session/setup/restore/disks": () => ({ items }) })
    await heading("Where is your backup?")
    await click(document.querySelector("input[name=way][aria-label='In a place']")!)
    await click(await button("Continue"))
    await heading("Where is it?")
    await click(document.querySelector("input[name=kind][aria-label='Another disk']")!)
    await until(() => document.body.textContent?.includes(t("setup.restore.disksNone")), "no disk")
    expect(byText("button", "Look there")?.hasAttribute("disabled")).toBe(true)
    expect(document.querySelector("[name=folder]")).toBeNull()
    items = [
      { id: "0b1e7a52-3c4d-4e5f-8a9b-0c1d2e3f4a5b", model: "Seagate One", serial: "S1", size: 4e12 },
      { id: "7f6e5d4c-3b2a-4190-8f7e-6d5c4b3a2918", model: "", serial: "", size: 2e12 },
    ]
    await until(() => document.querySelector("input[name=disk]"), "the disk")
    expect(byText("button", "Look there")?.hasAttribute("disabled")).toBe(true)
    await click(document.querySelector("input[name=disk][aria-label='Seagate One, 4 TB']")!)
    await click(await button("Look there"))
    await heading("Your backup key")
    expect(a.net.sent("POST", "/session/setup/restore/place")).toEqual([
      {
        token: expect.stringMatching(/^link/),
        place: { kind: "disk", name: "Another disk", disk: "0b1e7a52-3c4d-4e5f-8a9b-0c1d2e3f4a5b" },
      },
    ])
  },
  waits,
)

test(
  "a file that is no backup says so and lets the owner choose again",
  async () => {
    arrivals({}, { files: [{ name: "a.popcan", size: 1, got: 1 }], error: "other", from: "file" })
    await click(await button("Continue"))
    await heading("This is not a Popcan backup")
    await click(await button(/^a\.popcan/))
    await heading("Your backup key")
  },
  waits,
)

test(
  "a server that cannot restart itself shows the command and goes on by itself",
  async () => {
    const a = arrivals({}, { state: "ready", canRestart: false })
    await heading("Is the old server off?")
    expect(document.body.textContent).toContain("podman restart popcan")
    expect(byText("button", "It is off, restart")).toBeUndefined()
    a.session.hasOwner = true
    await heading("Your Popcan is here")
  },
  waits,
)

test("an upload goes on where the line broke", async () => {
  let got = 0
  let calls = 0
  const offsets: number[] = []
  const real = globalThis.fetch
  globalThis.fetch = (async (at: string, init: RequestInit) => {
    if (init.method === "POST") return Response.json({ ...EMPTY, upload: { name: "a.popcan", size: 10, got } })
    offsets.push(Number(new URL(at, "http://localhost").searchParams.get("from")))
    if (++calls === 2) {
      got += 1
      throw new TypeError("the line broke")
    }
    got += (init.body as Blob).size
    return Response.json({ name: "a.popcan", size: 10, got })
  }) as unknown as typeof fetch
  stop = () => (globalThis.fetch = real)
  const news: boolean[] = []
  await upload({
    token: "link",
    file: new Blob(["0123456789"]),
    from: 0,
    signal: new AbortController().signal,
    onNews: (n) => news.push(n.broken === true),
    piece: 4,
    againMs: 1,
  })
  expect(offsets).toEqual([0, 4, 5, 9])
  expect(got).toBe(10)
  expect(news).toEqual([false, true, false, false])
})

test("an upload of another file ends at once", async () => {
  const net = serve({ "PUT /session/setup/restore/upload": () => new Refusal(415) })
  stop = net.stop
  const { signal } = new AbortController()
  const failed = await upload({ token: "link", file: new Blob(["x"]), from: 0, signal, onNews: () => undefined }).catch(
    (e: unknown) => e,
  )
  expect(failed).toMatchObject({ status: 415 })
  expect(net.asked.length).toBe(1)
})

/** The operations of a sign-in at a cloud, which answer what `at` holds. */
function cloudAt(at: { state: "waiting" | "ready" | "denied" }): Record<string, Route> {
  const base = "/session/setup/restore"
  const now = () => ({
    id: "si_1",
    cloud: "google",
    page: "https://www.google.com/device",
    code: "ABCD-EFGH",
    until: 1_798_200_000,
    ...at,
  })
  return {
    [`POST ${base}/clouds`]: () => ({ items: ["google"], own: true }),
    [`POST ${base}/sign-in`]: now,
    [`POST ${base}/sign-in-get`]: now,
  }
}

async function toGoogle() {
  await heading("Where is your backup?")
  await click(document.querySelector("input[name=way][aria-label='In a place']")!)
  await click(await button("Continue"))
  await heading("Where is it?")
  await click(await until(() => document.querySelector("input[name=kind][aria-label='Google Drive']"), "Google Drive"))
}

test(
  "a backup at Google Drive is found after a sign-in that goes on by itself",
  async () => {
    const at: { state: "waiting" | "ready" | "denied" } = { state: "waiting" }
    const a = arrivals(cloudAt(at))
    await toGoogle()
    expect(document.querySelector("[name=host]")).toBeNull()
    await click(await button("Sign in to Google"))
    await heading("Sign in to Google")
    expect(document.body.textContent).toContain("ABCD-EFGH")
    at.state = "ready"
    await until(() => a.net.sent("POST", "/session/setup/restore/place").length > 0, "the place")
    await heading("Your backup key")
    expect(a.net.sent("POST", "/session/setup/restore/place")).toEqual([
      {
        token: expect.stringMatching(/^link/),
        place: { kind: "google", name: "Google Drive", signIn: "si_1" },
      },
    ])
  },
  waits,
)

test(
  "a sign-in that was not allowed says so, and the own registration of the old server can be used",
  async () => {
    const at: { state: "waiting" | "ready" | "denied" } = { state: "denied" }
    const a = arrivals(cloudAt(at))
    await toGoogle()
    await click(await until(() => document.querySelector("input[name=own]"), "own"))
    await type("[name=client]", "mine")
    await click(await button("Sign in to Google"))
    await button("Begin again")
    expect(document.body.textContent).toContain("You did not allow it there.")
    expect(a.net.sent("POST", "/session/setup/restore/sign-in")).toEqual([
      { token: expect.stringMatching(/^link/), cloud: "google", client: "mine" },
    ])
  },
  waits,
)

test(
  "a sign-in the server no longer knows is told in plain words",
  async () => {
    const at: { state: "waiting" | "ready" | "denied" } = { state: "waiting" }
    arrivals({
      ...cloudAt(at),
      "POST /session/setup/restore/place": () =>
        new Refusal(422, { errors: [{ location: "body.signIn", message: "no" }] }),
    })
    await toGoogle()
    await click(await button("Sign in to Google"))
    await heading("Sign in to Google")
    at.state = "ready"
    await until(() => byText("[role=alert]", "That took too long. Begin again."), "why")
    await heading("Where is it?")
  },
  waits,
)
