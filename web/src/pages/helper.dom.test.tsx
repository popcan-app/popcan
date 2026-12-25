import { afterEach, expect, test } from "bun:test"
import { button, byText, click, heading, mount, resize, settle, type, until, type Mounted } from "../testing/dom"
import { Refusal, serve, type Route } from "../testing/server"

const { default: HelperPage } = await import("./helper")

class Screen extends EventTarget {
  static OPEN = 1
  static all: Screen[] = []
  readyState = 1
  sent: string[] = []
  constructor() {
    super()
    Screen.all.push(this)
  }
  send(text: string) {
    this.sent.push(text)
  }
  close() {
    this.readyState = 3
  }
  frame() {
    const say = (data: unknown) => this.dispatchEvent(new MessageEvent("message", { data }))
    say(JSON.stringify({ type: "size", width: 1080, height: 2280 }))
    say(new Blob(["x"]))
  }
  end() {
    this.readyState = 3
    this.dispatchEvent(new Event("close"))
  }
}

const real = globalThis.WebSocket
let links = 0
let app: Mounted | undefined
let server: ReturnType<typeof serve> | undefined

afterEach(() => {
  app?.unmount()
  app = undefined
  server?.stop()
  Screen.all = []
  globalThis.WebSocket = real
  resize(1280)
})

const gone = () => new Refusal(410)
const link = { mode: "control", display: 0, expires: 1_800_000_000, private: false }

function open(routes: Record<string, Route>) {
  globalThis.WebSocket = Screen as unknown as typeof WebSocket
  server = serve(routes)
  app = mount(<HelperPage token={`a-token-of-twenty-letters-${++links}`} />)
}

const screen = () => until(() => Screen.all.at(-1), "the screen")
const status = (text: string) => until(() => byText("[role=status]", text), text)

for (const width of [1440, 390])
  test(`a helper waits, controls the phone and hears that it is over at ${width}`, async () => {
    resize(width)
    let over = false
    let claimed = false
    open({
      "GET /help/visit": () => (claimed && !over ? link : gone()),
      "POST /help/claim": () => {
        if (claimed) return gone()
        claimed = true
        return link
      },
    })
    await heading("Help with a phone")
    await status("Connecting")
    expect(byText("button", "Type")).toBeUndefined()
    const live = await screen()
    live.frame()
    await status("You see the phone's screen now.")
    if (width === 390) {
      expect(document.body.textContent).not.toContain("You can tap, swipe")
      const more = await button("More")
      expect(more.getAttribute("aria-expanded")).toBe("false")
      await click(more)
    }
    expect(document.body.textContent).toContain("You can tap, swipe and type on it.")
    expect(document.body.textContent).toContain("or earlier if the owner stops it")
    expect(document.querySelectorAll("[name=text]")).toHaveLength(1)
    const back = await until(
      () =>
        [...document.querySelectorAll("button")].find(
          (b) => (b.getAttribute("aria-label") ?? b.textContent?.trim()) === "Back",
        ),
      "Back",
    )
    await click(back)
    await type("[name=text]", "harbour")
    await click(await button("Type"))
    expect(live.sent.map((s) => JSON.parse(s) as unknown)).toEqual([
      { type: "key", code: 4 },
      { type: "text", text: "harbour" },
    ])
    over = true
    live.end()
    await heading("Help has ended. Thank you")
    await until(() => document.activeElement?.tagName === "H1", "the title has the focus")
    expect(document.body.textContent).toContain("You can close this page")
  })

test("a screen that is hidden says why and takes no typing", async () => {
  open({ "GET /help/visit": () => ({ ...link, private: true }) })
  await heading("Wait a moment")
  expect(document.body.textContent).toContain("The owner is signing in on this screen")
  expect(document.body.textContent).toContain("Hidden for now")
  expect(Screen.all).toHaveLength(0)
  expect(document.querySelector("[name=text]")).toBeNull()
})

test("a phone that does not answer is not called hidden", async () => {
  open({ "GET /help/visit": () => link })
  ;(await screen()).end()
  await settle()
  await status("Connecting")
  expect(byText("h1", "Wait a moment")).toBeUndefined()
})

test("who may only look gets no controls", async () => {
  open({ "GET /help/visit": () => ({ ...link, mode: "view" }) })
  ;(await screen()).frame()
  await status("You see the phone's screen now.")
  expect(document.body.textContent).toContain("tell them what you see")
  expect(document.querySelector("[aria-label='Phone controls']")).toBeNull()
})

test("typing that does not reach the phone stays in the field", async () => {
  open({ "GET /help/visit": () => link })
  const live = await screen()
  live.frame()
  await type("[name=text]", "harbour")
  live.readyState = 3
  await click(await button("Type"))
  await until(() => byText("[data-slot=field-error]", /did not reach the phone/), "the error")
  expect(document.querySelector<HTMLInputElement>("[name=text]")?.value).toBe("harbour")
})

test("a dead link says so, and a server that is away does not end the help", async () => {
  open({ "GET /help/visit": gone, "POST /help/claim": gone })
  await heading("This help link has ended")
  app?.unmount()
  server?.stop()
  open({ "GET /help/visit": () => new Refusal(503) })
  await status("Connecting")
  await until(() => server?.asked.length === 1, "asked")
  await settle()
  expect(byText("h1", /ended/)).toBeUndefined()
})
