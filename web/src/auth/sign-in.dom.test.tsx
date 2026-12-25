import { afterEach, expect, test } from "bun:test"
import { useState } from "react"
import { button, byText, click, goTo, heading, mount, settle, type, until, type Mounted } from "../testing/dom"
import { Refusal, serve, type Route } from "../testing/server"

const { RecoverLink, SignIn } = await import("./sign-in")
const { Erased, RestartPage, Unreachable } = await import("./states")
const kept = await import("../lib/kept-text")
const { restartPopcan, useRestarting, endRestart } = await import("../lib/restart")
const { SessionEndWarning } = await import("../shell/session-end")
const { Reauth } = await import("../shell/reauth")

let app: Mounted | undefined
let server: ReturnType<typeof serve> | undefined
const start = (routes: Record<string, Route>) => (server = serve(routes))

afterEach(() => {
  app?.unmount()
  app = undefined
  server?.stop()
  kept.testing.clear()
  Reflect.deleteProperty(window, "PublicKeyCredential")
  Reflect.deleteProperty(navigator, "credentials")
  goTo("/")
})

const wrong = (text: RegExp) => until(() => byText("[data-slot=field-error]", text), `error ${text}`)

function passkeys(get: () => Promise<unknown>) {
  Object.defineProperty(window, "isSecureContext", { configurable: true, value: true })
  Object.defineProperty(window, "PublicKeyCredential", { configurable: true, value: () => undefined })
  Object.defineProperty(navigator, "credentials", { configurable: true, value: { get, create: get } })
}

test("a wrong password is said, and too many tries ask to wait", async () => {
  let tries = 0
  let done = 0
  start({ "POST /session/password": () => (++tries === 1 ? new Refusal(401) : new Refusal(429, { retryAfter: 580 })) })
  app = mount(<SignIn passkeys={0} onDone={() => done++} />)
  await heading("Welcome back")
  await click(await button("Sign in"))
  await wrong(/Type your password first/)
  await type("[name=password]", "not the right one")
  await click(await button("Sign in"))
  await wrong(/not the right password/)
  await click(await button("Sign in"))
  await heading("Too many wrong passwords")
  expect(document.body.textContent).toContain("Wait 10 minutes")
  await click(await button("Use a recovery code"))
  await heading("Use a recovery code")
  expect(document.activeElement?.getAttribute("name")).toBe("code")
  expect(done).toBe(0)
})

test("a passkey that is stopped leaves the way to the password", async () => {
  passkeys(() => Promise.reject(new DOMException("", "NotAllowedError")))
  start({
    "POST /session/passkey/begin": () => ({ ceremony: "c", options: { publicKey: { challenge: "AA" } } }),
  })
  app = mount(<SignIn passkeys={1} onDone={() => undefined} />)
  await click(await button("Sign in with a passkey"))
  await until(() => byText("[role=status]", /No passkey was used/), "the calm line")
  await click(await button("Use the password"))
  expect(document.querySelector("[name=password]")).not.toBeNull()
})

const begun = () => ({ ceremony: "c", options: { publicKey: { challenge: "AA" } } })
const answer = {
  id: "k",
  rawId: new ArrayBuffer(1),
  type: "public-key",
  response: {
    clientDataJSON: new ArrayBuffer(1),
    authenticatorData: new ArrayBuffer(1),
    signature: new ArrayBuffer(1),
    userHandle: null,
  },
}

test("a passkey given after Cancel is not sent", async () => {
  let give: ((v: unknown) => void) | undefined
  let done = 0
  passkeys(() => new Promise((resolve) => (give = resolve)))
  const s = start({ "POST /session/passkey/begin": begun, "POST /session/password": () => ({}) })
  app = mount(<SignIn passkeys={1} onDone={() => done++} />)
  await click(await button("Sign in with a passkey"))
  await until(() => give, "the browser asks")
  await click(await button("Cancel"))
  give?.(answer)
  await click(await button("Use the password"))
  await type("[name=password]", "four calm green kettles")
  await click(await button("Sign in"))
  await until(() => done === 1, "signed in with the password")
  expect(s.sent("POST", "/session/passkey/finish")).toEqual([])
  expect(s.sent("DELETE", "/session")).toEqual([])
})

test("a cancel that comes too late signs out before another sign-in", async () => {
  let finish: (() => void) | undefined
  let done = 0
  passkeys(() => Promise.resolve(answer))
  const s = start({
    "POST /session/passkey/begin": begun,
    "POST /session/passkey/finish": () => new Promise((resolve) => (finish = () => resolve({}))),
    "DELETE /session": () => ({}),
    "POST /session/password": () => ({}),
  })
  app = mount(<SignIn passkeys={1} onDone={() => done++} />)
  await click(await button("Sign in with a passkey"))
  await until(() => finish, "the server is asked")
  await click(await button("Cancel"))
  await click(await button("Use the password"))
  await type("[name=password]", "four calm green kettles")
  await click(await button("Sign in"))
  await settle()
  expect(s.sent("POST", "/session/password")).toEqual([])
  finish?.()
  await until(() => done === 1, "signed in with the password")
  const order = s.asked.filter((a) => a.path === "/session" || a.path === "/session/password").map((a) => a.method)
  expect(order).toEqual(["DELETE", "POST"])
})

test("a sign-in the server took while its page went away stays", async () => {
  let finish: (() => void) | undefined
  let done = 0
  passkeys(() => Promise.resolve(answer))
  const s = start({
    "POST /session/passkey/begin": begun,
    "POST /session/passkey/finish": () => new Promise((resolve) => (finish = () => resolve({}))),
    "DELETE /session": () => ({}),
  })
  app = mount(<SignIn passkeys={1} onDone={() => done++} />)
  await click(await button("Sign in with a passkey"))
  await until(() => finish, "the server is asked")
  app.unmount()
  app = undefined
  finish?.()
  await until(() => done === 1, "signed in")
  expect(s.sent("DELETE", "/session")).toEqual([])
})

test("a confirmation that was closed is not sent", async () => {
  let give: ((v: unknown) => void) | undefined
  let done = 0
  passkeys(() => new Promise((resolve) => (give = resolve)))
  const s = start({
    "GET /session": () => ({ signedIn: true, hasOwner: true, hasPassword: true, passkeys: 1 }),
    "POST /session/passkey/begin": begun,
  })
  app = mount(<Reauth open onOpenChange={() => undefined} onDone={() => done++} />)
  await click(await until(() => document.querySelector("[data-slot=confirm-its-you-passkey]"), "the passkey"))
  await until(() => give, "the browser asks")
  app.unmount()
  app = undefined
  give?.(answer)
  await settle()
  await settle()
  expect(s.sent("POST", "/session/passkey/finish")).toEqual([])
  expect(done).toBe(0)
})

const toFresh = async () => {
  await type("[name=code]", "abcd-efgh-jkmn")
  await click(await button("Continue"))
  await heading("Set a new password")
  await fillFresh()
}

const fillFresh = async () => {
  const fields = await until(() => {
    const all = document.querySelectorAll<HTMLInputElement>("input")
    return all.length >= 2 ? all : undefined
  }, "two fields")
  for (const f of fields) {
    Object.getOwnPropertyDescriptor(Object.getPrototypeOf(f), "value")?.set?.call(f, "four calm green kettles")
    f.dispatchEvent(new Event("input", { bubbles: true }))
    await settle()
  }
  await click(await button("Save and sign in"))
}

test("a recovery code leads to a new password, and one that is too late starts over", async () => {
  let late = true
  let done = 0
  start({
    "POST /session/recover/code": () => ({ token: "t", expires: Date.now() / 1000 + 900 }),
    "POST /session/recover": () => (late ? new Refusal(400, { code: "link-expired" }) : {}),
    "GET /session/recovery-codes": () => ({ left: 9 }),
  })
  app = mount(<SignIn passkeys={0} start="code" onDone={() => done++} />)
  await toFresh()
  await heading("Time is up")
  await click(await button("Use another code"))
  late = false
  await toFresh()
  await heading("You are in again")
  await until(() => document.body.textContent?.includes("9 recovery codes"), "codes left")
  await click(await button("Open Popcan"))
  expect(done).toBe(1)
})

test("a dead recovery link shows how to get another one", async () => {
  goTo("/recover#old")
  start({ "POST /session/setup/check": () => new Refusal(400, { code: "link-used" }) })
  app = mount(<RecoverLink passkeys={0} onDone={() => undefined} />)
  await heading("This link no longer works")
  expect(document.body.textContent).toContain("podman exec popcan popcan recover-link")
  expect(document.body.textContent).toContain("starts with localhost")
})

test("a recovery page that is loaded again after the new password leads into the panel", async () => {
  goTo("/recover#good")
  start({ "POST /session/setup/check": () => ({ ok: true }), "POST /session/recover": () => ({}) })
  app = mount(<RecoverLink passkeys={0} onDone={() => undefined} />)
  await heading("Set a new password")
  await fillFresh()
  await heading("You are in again")
  expect(window.location.pathname + window.location.hash).toBe("/recover")
  app.unmount()
  app = mount(<RecoverLink passkeys={0} signedIn onDone={() => undefined} />)
  await until(() => window.location.pathname === "/", "the panel")
  expect(byText("h1", "This link no longer works")).toBeUndefined()
})

test("an empty Popcan names what stays and takes the focus", async () => {
  app = mount(<Erased />)
  const title = await heading("Popcan is empty")
  await until(() => document.activeElement === title, "the focus")
  expect(document.querySelectorAll("li")).toHaveLength(2)
  await button("I have the link")
})

test("an open text survives a reload, one with a code does not, and signing out forgets both", async () => {
  kept.noteText("home", "book a table")
  kept.noteText("talk:1", "the code is 482913")
  expect(sessionStorage.getItem("popcan.kept-text")).not.toContain("482913")
  kept.testing.reload()
  expect(kept.keptText("home")).toBe("book a table")
  expect(kept.keptText("talk:1")).toBe("")
  kept.noteText("chat:a", "half a question")
  kept.testing.reload()
  expect(kept.keptTexts("chat:")).toEqual({ a: "half a question" })
  kept.noteText("chat:a", "")
  kept.forgetText()
  kept.testing.reload()
  expect(kept.hasKeptText()).toBe(false)
})

test("an open text is held when the sign-in ends and comes back", async () => {
  function Field() {
    const [text, setText] = kept.useKeptText("talk:1")
    return <input name="talk" value={text} onChange={(e) => setText(e.target.value)} />
  }
  app = mount(<Field />)
  await type("[name=talk]", "half a message")
  await until(kept.hasOpenText, "the text is noted")
  kept.holdOpenText()
  app.unmount()
  app = mount(<SignIn passkeys={0} ended kept={kept.hasKeptText()} onDone={() => undefined} />)
  await heading("Sign in to go on")
  expect(document.body.textContent).toContain("is kept in this tab")
  app.unmount()
  app = mount(<Field />)
  await until(() => document.querySelector<HTMLInputElement>("[name=talk]")?.value === "half a message", "the text")
  await until(() => !kept.hasKeptText(), "the text is given back once")
})

test("a sign-in that cannot get longer offers to sign in again", async () => {
  let again = 0
  start({ "POST /session/extend": () => new Refusal(409) })
  app = mount(
    <SessionEndWarning expires={Date.now() / 1000 + 60} onChanged={() => undefined} onSignIn={() => again++} />,
  )
  await click(await button("Stay signed in"))
  await click(await button("Sign in again now"))
  expect(again).toBe(1)
})

test("the restart page stands until a server that started later answers", async () => {
  let started = 100
  start({
    "GET /system/restart": () => ({ started }),
    "POST /system/restart": () => undefined,
  })
  let back = 0
  function Page() {
    const restart = useRestarting()
    return restart ? <RestartPage restart={{ ...restart, at: Date.now() - 200_000 }} onBack={() => back++} /> : null
  }
  app = mount(<Page />)
  await restartPopcan()
  await heading("This takes longer than usual")
  await click(await button("Try now"))
  await until(() => byText("[role=status]", "Still no answer."), "still no answer")
  expect(back).toBe(0)
  started = 200
  await click(await button("Try now"))
  await until(() => back === 1, "back")
  endRestart()
})

test("confirming asks for the password without a passkey and says when to wait", async () => {
  let done = 0
  let wait = true
  start({ "POST /session/password": () => (wait ? new Refusal(429, { retryAfter: 61 }) : {}) })
  app = mount(<Reauth open onOpenChange={() => undefined} onDone={() => done++} />)
  await type("[role=dialog] input[type=password]", "four calm green kettles")
  await click(await button(/^(Confirm|Continue)$/))
  await until(() => document.body.textContent?.includes("Wait 2 minutes"), "the wait")
  wait = false
  await click(await button(/^(Confirm|Continue)$/))
  await until(() => done === 1, "confirmed")
})

test("Try now says there is no answer only once there was none", async () => {
  let fail: (() => void) | undefined
  function Page() {
    const [error, setError] = useState(new Error("away"))
    fail = () => setError(new Error("away"))
    return <Unreachable error={error} onRetry={() => undefined} />
  }
  app = mount(<Page />)
  await click(await button("Try now"))
  await until(() => byText("button", "Trying"), "the try")
  expect(byText("[role=status]", "Still no answer.")).toBeUndefined()
  fail?.()
  await until(() => byText("[role=status]", "Still no answer."), "still no answer")
})

test("confirming asks an owner without a passkey for the password", async () => {
  passkeys(() => Promise.reject(new Error("never asked")))
  start({ "GET /session": () => ({ signedIn: true, hasOwner: true, hasPassword: true, passkeys: 0 }) })
  app = mount(<Reauth open onOpenChange={() => undefined} onDone={() => undefined} />)
  await until(() => document.querySelector("[role=dialog] input[type=password]"), "the password")
  expect(byText("[role=dialog] button", /passkey/i)).toBeUndefined()
})
