import { expect, test } from "bun:test"
import { readFileSync } from "node:fs"
import { renderToStaticMarkup } from "react-dom/server"
import { t } from "../../i18n"
import { Trademarks } from "./trademarks"

const readme = readFileSync(new URL("../../../../README.md", import.meta.url), "utf8")

test("the panel and the README carry the same trademark notice", () => {
  const shown = renderToStaticMarkup(<Trademarks />)
    .replace(/<[^>]+>/g, "")
    .replace(/[“”]|&quot;/g, '"')
  expect(shown).toStartWith("Popcan is an independent product.")
  expect(readme).toContain(shown)
})

test("the panel, the README and the image say the same about what Popcan is", () => {
  const dockerfile = readFileSync(new URL("../../../../images/popcan/Dockerfile", import.meta.url), "utf8")
  const line = t("settings.about.tagline")
  expect(line).toBe("A virtual phone on your own server. Runs Android apps.")
  expect(readme).toContain(line)
  expect(dockerfile).toContain(`org.opencontainers.image.description="${line}"`)
})
