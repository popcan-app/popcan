import { afterEach, beforeEach, expect, test } from "bun:test"
import "../testing/dom"

const { holdLeaving, navigate } = await import("./router")

let asks: (() => void)[] = []
let release = () => {}

const close = () => {
  const e = new Event("beforeunload", { cancelable: true })
  window.dispatchEvent(e)
  return e.defaultPrevented
}

beforeEach(() => {
  history.replaceState(null, "", "/a")
  asks = []
  release = holdLeaving((go) => asks.push(go))
})

afterEach(() => release())

test("a page that is held stays until its question is answered", () => {
  navigate("/b")
  expect(location.pathname).toBe("/a")
  asks[0]!()
  expect(location.pathname).toBe("/b")
  navigate("/c")
  expect(location.pathname).toBe("/c")
})

test("the browser's way back asks too and leads where it wanted to go", () => {
  history.replaceState(null, "", "/before")
  window.dispatchEvent(new PopStateEvent("popstate"))
  expect(location.pathname).toBe("/a")
  asks[0]!()
  expect(location.pathname).toBe("/before")
})

test("closing the window is asked about only while the page is held", () => {
  expect(close()).toBe(true)
  release()
  expect(close()).toBe(false)
  navigate("/b")
  expect([location.pathname, asks.length]).toEqual(["/b", 0])
})
