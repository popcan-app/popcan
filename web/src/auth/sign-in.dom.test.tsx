import { afterEach, expect, test } from "bun:test"
import { useState } from "react"
import { button, byText, click, goTo, heading, mount, settle, type, until, type Mounted } from "../testing/dom"
import { Refusal, serve, type Route } from "../testing/server"

const { RecoverLink, SignIn } = await import("./sign-in")
const { RestartPage, Unreachable } = await import("./states")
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

const toFresh = async () => {
  await type("[name=code]", "abcd-efgh-jkmn")
  await click(await button("Continue"))
  await heading("Set a new password")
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
  await button("Trying")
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
