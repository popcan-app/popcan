import { expect, test } from "bun:test"
import type { AppGesture, GlobalAction } from "./a11y-mirror"
import { KEY_BACK, KEY_HOME, type StreamInput } from "./device-stream"
import { appGesture, phoneInput, type PhoneWays } from "./phone-input"

function ways(o: { video?: boolean; mirror?: boolean; view?: PhoneWays["view"]; refuses?: boolean }) {
  const log: string[] = []
  const input = phoneInput({
    display: 3,
    view: o.view ?? "text",
    stream: {
      size: o.video ? { width: 1000, height: 2000 } : undefined,
      send: (i: StreamInput) => {
        if (o.video) log.push(`video ${i.type}`)
        return o.video === true
      },
    },
    mirror: {
      status: o.mirror ? "live" : "connecting",
      global: (a: GlobalAction) => log.push(`mirror ${a}`) > 0,
      gesture: (g: AppGesture) => log.push(`mirror ${g.kind}`) > 0,
    },
    failed: () => log.push("failed"),
    press: (display, code) => {
      log.push(`press ${display} ${code}`)
      return o.refuses ? Promise.reject(new Error("gone")) : Promise.resolve()
    },
  })
  return { log, input }
}

test("without video, keys and scrolling go past it", () => {
  const w = ways({ mirror: true })
  w.input.global("back")
  w.input.key(KEY_HOME)
  w.input.gesture("scrollDown")
  expect(w.log).toEqual(["mirror back", `press 3 ${KEY_HOME}`, "mirror swipe"])
})

test("Back works before the text view has connected, and scrolling says that it did not", () => {
  const w = ways({})
  w.input.global("back")
  w.input.gesture("scrollDown")
  expect(w.log).toEqual([`press 3 ${KEY_BACK}`, "failed"])
})

test("with video everything goes over it", () => {
  const w = ways({ video: true, mirror: true, view: "video" })
  w.input.global("back")
  w.input.key(KEY_HOME)
  w.input.gesture("scrollUp")
  expect(w.log).toEqual(["video key", "video key", "video swipe"])
})

test("a key the phone did not take is told", async () => {
  const w = ways({ refuses: true })
  w.input.key(KEY_BACK)
  await Promise.resolve()
  await Promise.resolve()
  expect(w.log.at(-1)).toBe("failed")
})

test("a gesture in fractions moves the way its button does", () => {
  expect(appGesture("longPress")).toEqual({ kind: "longPress", x: 0.5, y: 0.5 })
  const down = appGesture("scrollDown")
  expect(down).toMatchObject({ kind: "swipe", x: 0.5, x2: 0.5 })
  expect(down.y).toBeGreaterThan(down.y2 ?? 1)
  const left = appGesture("scrollLeft")
  expect(left.x2).toBeGreaterThan(left.x)
})
