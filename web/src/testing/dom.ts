import { GlobalRegistrator } from "@happy-dom/global-registrator"
import type { ReactNode } from "react"

if (!GlobalRegistrator.isRegistered) GlobalRegistrator.register({ url: "http://localhost/", width: 1280, height: 800 })

class Silent extends EventTarget {
  close() {}
}

Object.assign(globalThis, { EventSource: Silent, WebSocket: Silent })

const { createRoot } = await import("react-dom/client")

const TURN_MS = 2
const TURNS = 1_500

export const settle = () => new Promise<void>((resolve) => setTimeout(resolve, TURN_MS))

/** Waits until something is there: a page's file and its answers take a few turns. */
export async function until<T>(find: () => T | null | undefined | false, what: string): Promise<T> {
  for (let i = 0; i < TURNS; i++) {
    const found = find()
    if (found) return found
    await settle()
  }
  throw new Error(`never came: ${what}`)
}

export interface Mounted {
  unmount: () => void
}

export function mount(node: ReactNode): Mounted {
  const container = document.createElement("div")
  document.body.append(container)
  const root = createRoot(container)
  root.render(node)
  return {
    unmount: () => {
      root.unmount()
      container.remove()
    },
  }
}

export async function click(element: Element): Promise<void> {
  const init = { bubbles: true, cancelable: true, button: 0, pointerId: 1, pointerType: "mouse" }
  element.dispatchEvent(new PointerEvent("pointerdown", init))
  element.dispatchEvent(new MouseEvent("mousedown", init))
  if (element instanceof HTMLElement) element.focus()
  element.dispatchEvent(new PointerEvent("pointerup", init))
  element.dispatchEvent(new MouseEvent("mouseup", init))
  element.dispatchEvent(new MouseEvent("click", init))
  await settle()
}

/** A key on what has the focus. Enter presses a link or a button, as a browser does. */
export async function press(key: string): Promise<void> {
  const element = document.activeElement ?? document.body
  const init = { key, bubbles: true, cancelable: true }
  const goesOn = element.dispatchEvent(new KeyboardEvent("keydown", init))
  if (key === "Enter" && goesOn && element.matches("a[href], button"))
    element.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, button: 0 }))
  await settle()
  element.dispatchEvent(new KeyboardEvent("keyup", init))
  await settle()
}

export const byText = (selector: string, text: string | RegExp): HTMLElement | undefined =>
  [...document.querySelectorAll<HTMLElement>(selector)].find((e) =>
    typeof text === "string" ? e.textContent?.trim() === text : text.test(e.textContent ?? ""),
  )

/** A button that can be pressed: one that is still at work ignores a click. */
export const button = (text: string | RegExp): Promise<HTMLElement> =>
  until(() => byText("button:not(:disabled)", text), `button ${text}`)

export const heading = (text: string | RegExp): Promise<HTMLElement> => until(() => byText("h1", text), `title ${text}`)

/** Types into a field as a browser does, so that React hears it. */
export async function type(selector: string, text: string): Promise<void> {
  const field = await until(() => document.querySelector<HTMLInputElement>(selector), selector)
  Object.getOwnPropertyDescriptor(Object.getPrototypeOf(field), "value")?.set?.call(field, text)
  field.dispatchEvent(new Event("input", { bubbles: true }))
  await settle()
}

/** The size of the window, for pages that differ by it. */
export function resize(width: number, height = 800): void {
  ;(window as unknown as { happyDOM: { setViewport: (v: object) => void } }).happyDOM.setViewport({ width, height })
}

export function goTo(path: string): void {
  window.history.replaceState(null, "", path)
}
