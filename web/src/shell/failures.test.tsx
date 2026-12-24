import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { PageBoundary, Unreachable } from "./failures"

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
  const html = renderToStaticMarkup(<Unreachable onRetry={() => undefined} />)
  expect(html).toContain("Popcan does not answer")
  expect(html).toMatch(/<button[^>]*>.*Try again/)
})
