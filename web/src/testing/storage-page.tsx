import { mock } from "bun:test"
import { click, mount, until, type Mounted } from "./dom"
import { storageServer, world, type World } from "./storage"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { openPage, setNarrow, restore } = await import("./page")
const { StatusProvider } = await import("../shell/status")
const { default: StoragePage } = await import("../pages/storage")

let app: Mounted | undefined
let net: ReturnType<typeof storageServer> | undefined

/** Opens an address of Storage on a server in memory. */
export async function openStorage(
  path: string,
  w: World,
  { answers, narrow = false }: { answers?: Parameters<typeof storageServer>[1]; narrow?: boolean } = {},
) {
  setNarrow(narrow)
  net = storageServer(w, answers)
  app = await openPage(path, StoragePage)
  return net
}

/** Storage as it is on a server that has none, without a head to wait for. */
export function openWithout(): void {
  net = storageServer(world(), { "GET /shell": () => ({ counts: {}, serverName: "Test", tasks: [] }) })
  app = mount(
    <StatusProvider>
      <StoragePage match={{ params: {}, query: new URLSearchParams() }} />
    </StatusProvider>,
  )
}

/** The same request twice within half a second is sent once, so the next test waits for it. */
export async function closeStorage(): Promise<void> {
  app?.unmount()
  app = undefined
  document.body.replaceChildren()
  await new Promise((done) => setTimeout(done, 520))
  net?.stop()
  restore()
}

export const said = () => document.body.textContent ?? ""
export const shows = (what: string) =>
  until(() => said().includes(what), what).catch(() => {
    throw new Error(`never came: ${what}\nthere is: ${said()}`)
  })
export const dialog = () => document.querySelector<HTMLElement>("[role=dialog], [role=alertdialog]")

const PRESS = "button:not(:disabled), a[href]"
const nameOf = (e: Element) => (e.getAttribute("aria-label") ?? e.textContent ?? "").trim()

export const press = async (name: string) =>
  click(
    await until(
      () => [...(dialog() ?? document).querySelectorAll(PRESS)].find((e) => nameOf(e) === name),
      `${name}\nthere is: ${said()}`,
    ),
  )
export const row = async (text: string) =>
  click(
    await until(
      () => [...document.querySelectorAll("li a, li button")].find((e) => e.textContent?.includes(text)),
      text,
    ),
  )
export const offered = (name: string) =>
  [...(dialog() ?? document).querySelectorAll(PRESS)].some((e) => nameOf(e) === name)
export const pick = async (label: string) =>
  click(
    await until(
      () =>
        [...document.querySelectorAll("[role=radio]")].find((e) =>
          (e.closest("[data-slot=radio-group-item]") ?? e.parentElement)?.textContent?.includes(label),
        ),
      label,
    ),
  )
export const at = () => `${location.pathname}${location.search}`
