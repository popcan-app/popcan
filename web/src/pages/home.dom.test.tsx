import { afterEach, expect, mock, test } from "bun:test"
import { until, type Mounted } from "../testing/dom"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { openPage, restore, serve, setNarrow } = await import("../testing/page")
const { t } = await import("../i18n")
const { default: Home } = await import("./home")

let app: Mounted | undefined

afterEach(() => {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  restore()
})

const setup = { agentReady: true, finished: true, steps: [], phone: { off: false, ready: false, code: "host" } }

for (const path of ["/", "/?prompt=Order+milk"])
  test(`a phone that cannot start takes the task field from Home until it runs (${path})`, async () => {
    setNarrow(true)
    serve({ "/setup": setup, "/settings": [] })
    app = await openPage(path, Home)
    await until(() => document.body.textContent?.includes(t("home.phone.notYet")), "the sentence")
    expect(document.querySelector("textarea")).toBeNull()
    app.unmount()
    serve({ "/setup": { ...setup, phone: { off: false, ready: true } }, "/settings": [] })
    app = await openPage(path, Home)
    await until(() => document.querySelector("textarea"), "the task field")
    expect(document.body.textContent).not.toContain(t("home.phone.notYet"))
  })
