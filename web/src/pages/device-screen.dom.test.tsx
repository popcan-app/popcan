import { afterEach, expect, test } from "bun:test"
import { mount, press, settle, until, type Mounted } from "../testing/dom"
import type { DeviceStream, StreamInput } from "../lib/device-stream"

const { DeviceScreen } = await import("./device-screen")
const { StatusProvider } = await import("../shell/status")

let app: Mounted | undefined
const realFetch = globalThis.fetch

afterEach(() => {
  app?.unmount()
  app = undefined
  globalThis.fetch = realFetch
})

test("canvas click focuses stage, forwards keys and paste, and releases on outside focus", async () => {
  globalThis.fetch = (() =>
    Promise.resolve(
      new Response(JSON.stringify({}), { status: 200, headers: { "Content-Type": "application/json" } }),
    )) as unknown as typeof fetch

  const sent: StreamInput[] = []
  const stream: DeviceStream = {
    frame: undefined,
    size: { width: 1080, height: 2400 },
    status: "live",
    mode: "video",
    reduced: false,
    canvas: () => undefined,
    send: (input) => {
      sent.push(input)
      return true
    },
  }

  app = mount(
    <StatusProvider>
      <DeviceScreen stream={stream} label="Phone screen" keys />
      <button type="button">Outside</button>
    </StatusProvider>,
  )

  const stage = await until(() => document.querySelector<HTMLElement>('[role="application"]'), "stage")
  const canvas = await until(() => stage.querySelector("canvas"), "canvas")
  const outside = await until(() => document.querySelector("button"), "outside button")

  stage.getBoundingClientRect = () => ({
    left: 0,
    top: 0,
    width: 360,
    height: 800,
    right: 360,
    bottom: 800,
    x: 0,
    y: 0,
    toJSON: () => ({}),
  })

  const init = { bubbles: true, cancelable: true, button: 0, pointerId: 1, pointerType: "mouse" }
  canvas.dispatchEvent(new PointerEvent("pointerdown", init))
  canvas.dispatchEvent(new MouseEvent("mousedown", init))
  canvas.dispatchEvent(new PointerEvent("pointerup", init))
  canvas.dispatchEvent(new MouseEvent("mouseup", init))
  canvas.dispatchEvent(new MouseEvent("click", init))
  await settle()
  expect(document.activeElement).toBe(stage)
  expect(stage.querySelector("p")?.className).toBe("sr-only")

  await press("a")
  await press("Backspace")
  expect(sent.some((m) => m.type === "tap")).toBe(true)
  expect(sent).toContainEqual({ type: "text", text: "a" })
  expect(sent).toContainEqual({ type: "key", code: 67 })

  stage.dispatchEvent(new FocusEvent("blur", { relatedTarget: null }))
  await settle()
  expect(document.activeElement).toBe(stage)
  await press("b")
  expect(sent).toContainEqual({ type: "text", text: "b" })

  const paste = new Event("paste", { bubbles: true, cancelable: true })
  Object.defineProperty(paste, "clipboardData", { value: { getData: () => "hello" } })
  stage.dispatchEvent(paste)
  await settle()
  expect(sent).toContainEqual({ type: "text", text: "hello" })

  outside.focus()
  await settle()
  stage.focus()
  await settle()
  const count = sent.length
  await press("c")
  expect(sent.length).toBe(count)
})
