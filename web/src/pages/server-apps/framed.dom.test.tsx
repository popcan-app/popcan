import { afterEach, expect, test } from "bun:test"
import type { DoorOpening } from "../../api/api.gen"
import { mount, type Mounted, until } from "../../testing/dom"
import { restore, serve } from "../../testing/page"
import { FramedApp } from "./framed"

let page: Mounted | undefined
afterEach(() => {
  page?.unmount()
  page = undefined
  restore()
})

const FORM = { action: "https://notes.example.net/.popcan/enter", ticket: "once", frame: true }

function framed(answer: DoorOpening) {
  serve({ "POST /door/notes/open": answer })
  const sent: unknown[] = []
  page = mount(
    <FramedApp
      detail={{ id: "notes", title: "Notes" }}
      send={(o, target) => {
        sent.push([o, target])
        return () => undefined
      }}
    />,
  )
  return sent
}

test("an app gets its form in a frame that cannot lead the panel away", async () => {
  const sent = framed(FORM)
  const frame = await until(() => document.querySelector("iframe"), "the frame")
  await until(() => sent.length > 0, "the form")
  expect(sent).toEqual([[FORM, frame.name]])
  expect(frame.getAttribute("sandbox")).not.toContain("top-navigation")
  expect(frame.getAttribute("allow")).toContain("camera https://notes.example.net;")
  expect(document.querySelector("a")?.getAttribute("href")).toBe("/open/notes")
})

test("an app that works in no frame gets none", async () => {
  const sent = framed({ ...FORM, frame: false })
  await until(() => document.querySelector('[role="alert"]'), "the reason")
  expect(document.querySelector("iframe")).toBeNull()
  expect(sent).toEqual([])
})
