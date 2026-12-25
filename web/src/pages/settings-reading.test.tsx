import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import type { Settings } from "../lib/settings"
import { Reading } from "./settings-reading"

const draw = (values: Record<string, string>) => {
  const s: Settings = {
    ready: true,
    error: undefined,
    get: (k) => values[k] ?? "",
    def: () => undefined,
    put: () => Promise.resolve(),
    reset: () => Promise.resolve(),
    reload: () => undefined,
  }
  return renderToStaticMarkup(<Reading s={s} />)
}

test("the three positions say what an app can still notice", () => {
  const html = draw({ "a11y.reading": "hidden" })
  expect(html.match(/role="radio"/g)).toHaveLength(3)
  expect(html).toContain("Apps can still notice that accessibility is on")
  expect(html).toContain("except from the first web page it reads until reading pauses")
  expect(html).toContain("Agents and skills see only pictures")
  expect(html).toContain("pictures show them to agents too")
  expect(html).toContain("No app is kept from being read")
})

test("every app that is not read is named and can be read again", () => {
  const html = draw({ "a11y.reading": "off", "a11y.excludePackages": "com.example.bank,org.example.pay" })
  expect(html).toContain('aria-label="Read com.example.bank again"')
  expect(html).toContain('aria-label="Read org.example.pay again"')
  expect(html).not.toContain("No app is kept")
})
