import { afterEach, test } from "bun:test"
import type { AppOverview, Device } from "../../api/api.gen"
import { request } from "../../api/request"
import { t } from "../../i18n"
import { click, until } from "../../testing/dom"
import { openPage, Refusal, says } from "../../testing/settings-page"
import { AndroidPage } from "./android"

let page: ReturnType<typeof openPage> | undefined
afterEach(() => {
  page?.close()
  page = undefined
})

const device = {
  id: "phone",
  name: "Phone",
  state: "running",
  desired: "running",
  connected: true,
  ready: true,
  created: "2026-12-01T10:00:00Z",
  features: [],
  identity: {},
  resources: {},
} as unknown as Device
const overview = { phone: { state: "running", connected: true, off: false } } as AppOverview

const Android = () => (
  <AndroidPage
    device={device}
    overview={overview}
    live
    prefs={undefined}
    prefsError={undefined}
    setPrefs={() => {}}
    reload={() => {}}
  />
)

async function start() {
  // Another change in between, or the same request within half a second gets the answer of the last one.
  await request("DELETE", "/api/v1/nothing", undefined, undefined)
  await click(
    await until(() => document.querySelector<HTMLElement>('button[data-slot="link-row"]:not(:disabled)'), "the row"),
  )
  await says(t("apps.phone.image.title"))
  await click(
    await until(
      () =>
        [...document.querySelectorAll<HTMLElement>('[role="dialog"] button')].find(
          (b) => b.textContent === t("apps.phone.image.update"),
        ),
      "the button of the question",
    ),
  )
}

test("the download shows as soon as the update is asked for, and its result after it", async () => {
  const answer = Promise.withResolvers<unknown>()
  page = openPage(Android, {
    "POST /api/v1/device/image/update": () => answer.promise,
    "GET /api/v1/device": {
      ...device,
      download: { state: "downloading", update: true, bytes: 5, total: 20, since: 1, movedAt: 1 },
    },
  })
  await start()
  await says(t("apps.phone.download.updateTitle"))
  answer.resolve({ from: "a", to: "b", changed: true, rolledBack: false })
  await says(t("apps.phone.image.updated"))
})

test("an update whose answer was lost has not failed while it goes on", async () => {
  let going = true
  page = openPage(Android, {
    "POST /api/v1/device/image/update": () => {
      throw new Refusal(504)
    },
    "GET /api/v1/device": () => (going ? { ...device, work: { kind: "update", started: "" } } : device),
  })
  await start()
  await until(() => page?.asked.length === 2, "the update")
  await until(() => !document.querySelector('[role="alert"]'), "no error")
  going = false
  await start()
  await until(() => document.querySelector('[role="alert"]'), "the error of an update that ended")
})

test("an update that waits for the next server is not called up to date", async () => {
  page = openPage(Android, {
    "POST /api/v1/device/image/update": { from: "", to: "", changed: false, rolledBack: false, goesOn: true },
    "GET /api/v1/device": device,
  })
  await start()
  await says(t("apps.phone.image.goesOn"))
})
