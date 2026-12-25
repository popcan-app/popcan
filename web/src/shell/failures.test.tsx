import { afterEach, expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { ApiError } from "../api/request"
import { Unreachable } from "../auth/states"
import { attempt, clearFailure } from "../lib/act"
import type { Settings } from "../lib/settings"
import { Choice, Toggle } from "../pages/settings/parts"
import { FailureLine, PageBoundary } from "./failures"

afterEach(clearFailure)

test("a page that breaks leaves a way to load it again", () => {
  const boundary = new PageBoundary({ children: <p>page</p> })
  expect(renderToStaticMarkup(boundary.render())).toBe("<p>page</p>")
  boundary.state = PageBoundary.getDerivedStateFromError()
  const html = renderToStaticMarkup(boundary.render())
  expect(html).not.toContain("<p>page</p>")
  expect(html).toContain("This page did not load")
  expect(html).toMatch(/<button[^>]*>.*Reload/)
})

test("a server that does not answer at first can be asked again", () => {
  const html = renderToStaticMarkup(<Unreachable error={new Error("away")} onRetry={() => undefined} />)
  expect(html).toContain("Popcan does not answer")
  expect(html).toMatch(/<button[^>]*>.*Try now/)
})

test("what went wrong is said in a live region that is always there", async () => {
  expect(renderToStaticMarkup(<FailureLine />)).toContain('aria-live="assertive"')
  await attempt(() => Promise.reject(new ApiError(409, "the phone is off")))
  expect(renderToStaticMarkup(<FailureLine />)).toContain("the phone is off")
})

test("a setting that is not saved says so", async () => {
  const s: Settings = {
    ready: true,
    error: undefined,
    get: () => "false",
    def: () => undefined,
    put: () => Promise.reject(new ApiError(422, "not a valid value")),
    reset: () => Promise.resolve(),
    reload: () => undefined,
  }
  Toggle({ s, k: "x", label: "X" }).props.onCheckedChange(true)
  await Bun.sleep(0)
  expect(renderToStaticMarkup(<FailureLine />)).toContain("not a valid value")
  clearFailure()
  Choice({ s, k: "x", label: "X", options: [] }).props.onValueChange("a")
  await Bun.sleep(0)
  expect(renderToStaticMarkup(<FailureLine />)).toContain("not a valid value")
})
