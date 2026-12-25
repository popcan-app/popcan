import { afterEach, expect, mock, test } from "bun:test"
import { useLocation } from "../lib/router"
import { click, goTo, mount, type, until, type Mounted } from "../testing/dom"
import { serve } from "../testing/server"

void mock.module("../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { TaskComposer } = await import("./home-composer")
const { StatusProvider } = await import("../shell/status")
const kept = await import("../lib/kept-text")

let app: Mounted | undefined
let server: ReturnType<typeof serve> | undefined

afterEach(() => {
  app?.unmount()
  server?.stop()
  kept.testing.clear()
  goTo("/")
})

const Home = () => (useLocation() === "/" ? <TaskComposer prompt={undefined} /> : null)

test("a task that was started does not come back after a reload", async () => {
  goTo("/")
  server = serve({
    "GET /agent/status": () => ({ state: "ready", ready: true }),
    "GET /agent/connections": () => [],
    "POST /agent/chats": () => ({ id: "chat_1" }),
  })
  app = mount(
    <StatusProvider>
      <Home />
    </StatusProvider>,
  )
  await type("textarea", "book a table")
  expect(sessionStorage.getItem("popcan.kept-text")).toContain("book a table")
  const field = document.querySelector("textarea")
  await click(await until(() => field?.closest("form")?.querySelector("[type=submit]"), "start"))
  await until(() => window.location.pathname !== "/", "the chat")
  kept.testing.reload()
  expect(kept.keptText("home")).toBe("")
})
