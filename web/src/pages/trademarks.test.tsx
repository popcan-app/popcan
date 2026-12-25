import { expect, test } from "bun:test"
import { readFileSync } from "node:fs"
import { renderToStaticMarkup } from "react-dom/server"
import { Trademarks } from "./trademarks"

const readme = readFileSync(new URL("../../../README.md", import.meta.url), "utf8")

test("the panel and the README carry the same trademark notice", () => {
  const shown = renderToStaticMarkup(<Trademarks />)
    .replace(/<[^>]+>/g, "")
    .replace(/[“”]|&quot;/g, '"')
  expect(shown).toStartWith("Popcan is an independent product.")
  expect(readme).toContain(shown)
})
