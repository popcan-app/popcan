import { afterEach, expect, mock, test } from "bun:test"
import { byText, click, press, type, until, type Mounted } from "../../testing/dom"
import { serve, type Route } from "../../testing/server"
import { fakeAudio, speechServer } from "../../testing/speech"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { named, openPage, restore, setNarrow } = await import("../../testing/page")
const { default: Settings } = await import(".")
const { useFailure } = await import("../../lib/act")

let app: Mounted | undefined
let ends: (() => void)[] = []
const close = () => {
  app?.unmount()
  app = undefined
}
afterEach(() => {
  close()
  for (const end of ends) end()
  ends = []
  document.body.replaceChildren()
  restore()
})

const LIST = "/settings/components/languages"
const one = (code: string) => `/settings/components/language?code=${code}`

function Panel(props: Parameters<typeof Settings>[0]) {
  return (
    <>
      <Settings {...props} />
      <output id="failure">{useFailure()?.text}</output>
    </>
  )
}

async function open(
  path: string,
  options: Parameters<typeof speechServer>[0] & { narrow?: boolean; sound?: boolean } = {},
) {
  const { narrow = false, sound = true, ...rest } = options
  const speech = speechServer(rest)
  const values = new Map([["voice.versions", "newest"]])
  const routes: Record<string, Route> = {
    ...speech.routes,
    "GET /settings": () => [...values].map(([key, value]) => ({ key, value, kind: "string", group: "x", isSet: true })),
    "PUT /settings/*": (body, { path: at }) => {
      values.set(at.slice(at.lastIndexOf("/") + 1), (body as { value: string }).value)
      return {}
    },
  }
  setNarrow(narrow)
  const server = serve(routes)
  const audio = fakeAudio(speech.played, sound)
  ends.push(server.stop, audio.stop)
  app = await openPage(path, Panel)
  return { speech, server, audio, values }
}

const there = (name: string) => until(() => named(name), name)
const gone = (name: string) => until(() => !named(name), `no ${name}`)
const says = (text: string) => until(() => document.body.textContent?.includes(text), text)

for (const narrow of [false, true])
  test(`a language is found, heard and downloaded (${narrow ? "phone" : "desk"})`, async () => {
    const { speech, server, audio } = await open(LIST, { narrow })
    await says("No language yet.")
    await click(await there("Show all 9"))
    await until(() => byText("a", /^Cymraeg/), "all of them")
    await type("input[aria-label='Search languages']", "lietuviu")
    const found = await until(() => byText("ul[aria-label='Found languages'] a", /Lithuanian/), "Lithuanian")
    const native = found.querySelector("[lang]")
    expect([native?.getAttribute("lang"), native?.getAttribute("dir"), native?.textContent]).toEqual([
      "lt",
      "auto",
      "Lietuvių",
    ])
    await click(found)
    expect(window.location.search).toBe("?code=lt")
    await click(await there("Play a sample of Ingute"))
    expect(speech.played).toEqual(["/api/v1/speech/voices/lt-1/sample"])
    expect(server.sent("POST", "/speech/languages")).toEqual([])
    await click(await there("Stop the sample of Ingute"))
    expect(audio.sounding()).toBe(0)
    await click(await there("Add, 96 MB"))
    const bar = await until(() => document.querySelector("[aria-label='Downloading Lithuanian']"), "the bar")
    expect(bar.getAttribute("aria-valuenow")).toBe("46")
    expect(server.sent("POST", "/speech/languages")).toEqual([
      { choices: [{ language: "lt", understand: true, voice: "lt-1" }] },
    ])
    speech.finish()
    await there("Remove Lithuanian")
    await says("In use")
  })

test("the search says when there is nothing, and the title carries its language", async () => {
  await open(LIST)
  await type("input[aria-label='Search languages']", "klingon")
  await says("No language called “klingon”")
  close()
  await open(one("ar"))
  const title = await until(() => document.querySelector("h2 [lang=ar]"), "the title")
  expect(title.textContent).toBe("العربية")
  expect(title.getAttribute("dir")).toBe("auto")
  close()
  await open(one("ar"), { narrow: true })
  await until(() => document.querySelector("h1 [lang=ar][dir=auto]"), "the title of the phone")
})

test("a download is cancelled from the list and leaves nothing", async () => {
  const { speech } = await open(one("de"))
  await click(await there("Add, 96 MB"))
  await click(await there("Languages and voices"))
  await until(() => document.querySelector("[aria-label='Downloading German']"), "the bar in the list")
  await click(await there("Cancel the download of German"))
  await gone("Cancel the download of German")
  expect(speech.mine.size).toBe(0)
  await says("No language yet.")
})

test("a voice with terms is downloaded only after they were read and accepted", async () => {
  const { server } = await open(one("en"), { own: { en: "en-1" } })
  await click(await there("About Nova"))
  await says("By A maker. Licence: Fair use")
  await click(await there("Download Nova"))
  await says("Do no harm with this voice.")
  expect(server.sent("POST", "/speech/languages")).toEqual([])
  await click(await there("Choose another voice"))
  await gone("I agree, download")
  expect(server.sent("POST", "/speech/languages")).toEqual([])
  await click(await there("Download Nova"))
  await click(await until(() => byText("button:not(:disabled)", "I agree, download"), "agree"))
  await until(() => server.sent("POST", "/speech/languages").length === 1, "the download")
  expect(server.sent("POST", "/speech/languages")).toEqual([
    { choices: [{ language: "en", understand: true, voice: "en-3" }], terms: ["fair-use"] },
  ])
})

test("another voice is used, the old one removed, and the focus stays in its line", async () => {
  const { speech, server } = await open(one("en"), { own: { en: "en-2" } })
  await click(await there("Download Amy"))
  await until(() => document.querySelector("[aria-label='Downloading English']"), "the bar")
  speech.finish()
  await click(await there("Use Alan"))
  expect(document.activeElement?.getAttribute("aria-label")).toBe("About Alan")
  await click(await there("Remove Amy"))
  await there("Download Amy")
  expect(server.sent("PATCH", "/speech/languages/en")).toEqual([{ voice: "en-2" }])
})

test("the keyboard chooses a voice before the download", async () => {
  const { server } = await open(one("en"))
  ;(await there("Choose Alan")).focus()
  await press("Enter")
  await until(() => byText("li", /Alan.*Chosen/), "chosen")
  expect(document.activeElement?.getAttribute("aria-label")).toBe("About Alan")
  expect(server.sent("POST", "/speech/languages")).toEqual([])
})

test("understanding is turned off alone, and without a voice it asks to remove the language", async () => {
  const { server, speech } = await open(one("lt"), { own: { lt: "lt-1" } })
  await click(await until(() => document.querySelector("[role=switch]"), "the switch"))
  await until(() => speech.mine.get("lt")?.understood === false, "off")
  expect(server.sent("PATCH", "/speech/languages/lt")).toEqual([{ understand: false }])
  close()
  const next = await open(one("hr"), { own: { hr: "" } })
  await says("Nobody has shared a voice for this language")
  await click(await until(() => document.querySelector("[role=switch]"), "the switch"))
  await says("Remove Croatian?")
  await click(await until(() => byText("[role=alertdialog] button", "Remove Croatian"), "yes"))
  await until(() => next.speech.mine.size === 0, "removed")
  await until(() => window.location.pathname === LIST, "the list")
})

test("a full disk and a silent sample are said in words", async () => {
  const { server } = await open(one("lt"), { free: 2 ** 20, sound: false })
  await click(await there("Add, 96 MB"))
  await says("There is not enough room: 96 MB are needed, 1.0 MB are free.")
  expect(server.sent("POST", "/speech/languages")).toEqual([])
  await click(await there("Play a sample of Ingute"))
  await says("The sample could not be loaded.")
  await there("Play a sample of Ingute")
})

test("a download that was cut off says so and can be started again", async () => {
  const { speech } = await open(one("no"))
  await click(await there("Add, 96 MB"))
  await there("Cancel the download of Norwegian")
  Object.assign(speech.jobs[0]!.job, { status: "failed", code: "network" })
  await says("The download was cut off. Try again.")
  await there("Add, 96 MB")
})

test("a language Popcan only speaks says so and can be added", async () => {
  const { server } = await open(one("cy"))
  await says("Popcan can speak it, but cannot understand it yet.")
  await click(await there("Add, 63 MB"))
  await until(() => server.sent("POST", "/speech/languages").length === 1, "the download")
  expect(server.sent("POST", "/speech/languages")).toEqual([
    { choices: [{ language: "cy", understand: false, voice: "cy-1" }] },
  ])
})
