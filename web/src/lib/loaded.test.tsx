import { expect, mock, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { NeedsYou } from "../pages/requests/home-needs"
import { Grants } from "../pages/settings/grants"
import { NoFile } from "../pages/skills"
import { StatusProvider } from "../shell/status"
import { Loaded } from "./loaded"
import type { Query } from "./use-query"

void mock.module("./capture.worklet.ts?worker&url", () => ({ default: "" }))
const { Today } = await import("../pages/home")

const q = <T,>(over: Partial<Query<T>>): Query<T> => ({
  data: undefined,
  error: undefined,
  loading: false,
  updated: undefined,
  reload: () => undefined,
  ...over,
})
const draw = (of: Query<string[]>) =>
  renderToStaticMarkup(<Loaded q={of}>{(l) => (l.length === 0 ? "Nothing here" : l.join())}</Loaded>)

test("a list is called empty only once it is loaded", () => {
  expect(draw(q({ loading: true }))).toContain("Loading")
  const failed = draw(q({ error: new Error("down") }))
  expect(failed).toContain("Couldn&#x27;t load this")
  expect(failed).toContain("Try again")
  for (const html of [draw(q({ loading: true })), failed]) expect(html).not.toContain("Nothing here")
  expect(draw(q({ data: [] }))).toBe("Nothing here")
  expect(draw(q({ data: ["a"], error: new Error("down") }))).toBe("a")
})

test("Home and the standing permissions load before they say there is nothing", () => {
  const pages = [
    [<Today key="t" now={1_800_000_000_000} />, "Nothing planned today"],
    [<NeedsYou key="n" device={q({ loading: true })} setup={q({ loading: true })} />, "Nothing needs you"],
    [<Grants key="i" />, "No steps are allowed always"],
  ] as const
  for (const [page, empty] of pages) {
    const html = renderToStaticMarkup(<StatusProvider>{page}</StatusProvider>)
    expect(html).toContain("Loading")
    expect(html).not.toContain(empty)
  }
})

const text = (list: Query<unknown>, files: Query<unknown>) => renderToStaticMarkup(<NoFile list={list} files={files} />)

test("the skills page tells a failure from an empty place", () => {
  const ok = q<unknown>({ data: [] })
  const bad = q<unknown>({ error: new Error("down") })
  for (const html of [text(bad, ok), text(ok, bad)]) expect(html).toContain("Couldn&#x27;t load this")
  expect(text(q({ loading: true }), ok)).toContain("Loading")
  expect(text(ok, ok)).not.toContain("Couldn&#x27;t load this")
})
