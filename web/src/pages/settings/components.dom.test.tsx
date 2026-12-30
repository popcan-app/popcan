import { afterEach, expect, test } from "bun:test"
import { byText, click, until } from "../../testing/dom"
import { control, openPage, says, there } from "../../testing/settings-page"
import { speechServer } from "../../testing/speech"
import { Components } from "./components"

let page: ReturnType<typeof openPage> | undefined
afterEach(() => {
  page?.close()
  page = undefined
  window.history.replaceState(null, "", "/")
})

function open(speech: ReturnType<typeof speechServer>, narrow = false) {
  const asked = (method: string, path: string) => (body: unknown) =>
    speech.routes[`${method} ${path}`]!(body, { method, path, body, query: "" })
  const answers = Object.fromEntries(
    Object.keys(speech.routes)
      .filter((r) => !r.includes("*"))
      .map((r) => {
        const [method = "", path = ""] = r.split(" ")
        return [`${method} /api/v1${path}`, asked(method, path)]
      }),
  )
  page = openPage(Components, answers, { narrow, settings: { "voice.versions": "newest" } })
  return page
}

const own = { en: "en-1", lt: "lt-1" }

for (const narrow of [false, true])
  test(`what is here, its version and the people behind it (${narrow ? "phone" : "desk"})`, async () => {
    open(speechServer({ own }), narrow)
    await says("Version 1.4.0, the newest")
    await there("Play a sample of the Lithuanian voice")
    expect([...document.querySelectorAll("[lang=lt]")].map((e) => e.textContent)).toEqual(["Lietuvių", "Lietuvių"])
    for (const name of [
      "tinyasr",
      "Piper",
      "eSpeak NG",
      "Silero VAD",
      "ONNX Runtime",
      "A maker",
      "Everyone who took part",
    ])
      expect([name, byText("a", name)?.getAttribute("href")?.startsWith("https://")]).toEqual([name, true])
    await says("Voices: Amy, Ingute.")
    await click(await there("Change the voice for Lithuanian"))
    expect(window.location.pathname + window.location.search).toBe("/settings/components/language?code=lt")
  })

test("nothing is here yet: the page leads to the languages", async () => {
  open(speechServer())
  await says("Not installed.")
  expect(control("Remove speech and voices")).toBeUndefined()
  await click(await there("Choose languages"))
  expect(window.location.pathname).toBe("/settings/components/languages")
})

test("an update runs, fails its test and leaves the old version", async () => {
  const speech = speechServer({ own })
  Object.assign(speech.state, { newest: "1.5.0", newer: true })
  open(speech)
  await says("Version 1.4.0, 1.5.0 is there")
  await click(await there("Update now"))
  await says("Updating to 1.5.0")
  await says("Version 1.4.0 works until the new one is tried.")
  Object.assign(speech.state.update!, { status: "back", code: "trial" })
  await says("Version 1.5.0 did not pass its test")
  await there("Try again")
})

test("staying on a version is a setting", async () => {
  const p = open(speechServer({ own }))
  await click(await until(() => byText("[role=radio]", /^Stay on this version/), "fixed"))
  await until(() => p.asked.length > 0, "saved")
  expect(p.asked).toEqual([{ method: "PUT", path: "/api/v1/settings/voice.versions", body: { value: "fixed" } }])
  await until(() => byText("[role=radio][aria-checked=true]", /^Stay on this version/), "chosen")
})

test("all of it is removed after a question", async () => {
  const speech = speechServer({ own })
  open(speech)
  await click(await there("Remove speech and voices"))
  await says("This frees 123 MB.")
  await click(await there("Keep them"))
  expect(speech.mine.size).toBe(2)
  await click(await there("Remove speech and voices"))
  await click(await until(() => byText("[role=alertdialog] button", "Remove speech and voices"), "yes"))
  await says("Not installed.")
  expect(speech.mine.size).toBe(0)
})

test("a server without its container engine says so and offers no download", async () => {
  const speech = speechServer()
  speech.state.state = "unavailable"
  open(speech)
  await says("its container engine does not answer")
  expect(control("Choose languages")).toBeUndefined()
})
