import { devicesInputKey } from "../api/api.gen"
import type { AppGesture, GlobalAction, MirrorStatus } from "./a11y-mirror"
import {
  KEY_BACK,
  KEY_HOME,
  KEY_NOTIFICATIONS,
  KEY_RECENTS,
  type DeviceStream,
  type Size,
  type StreamInput,
} from "./device-stream"
import { gestureInput, type Gesture } from "./gestures"
import type { ScreenView } from "./prefs"

const GLOBAL_KEYS: Record<GlobalAction, number> = {
  back: KEY_BACK,
  home: KEY_HOME,
  recents: KEY_RECENTS,
  notifications: KEY_NOTIFICATIONS,
}

export interface PhoneWays {
  display: number
  view: ScreenView
  stream: Pick<DeviceStream, "send" | "size">
  mirror: {
    status: MirrorStatus
    global: (action: GlobalAction) => boolean
    gesture: (g: AppGesture) => boolean
  }
  /** Called when the phone did not take it. */
  failed: () => void
  press?: (display: number, code: number) => Promise<unknown>
}

export interface PhoneInput {
  key: (code: number) => void
  global: (a: GlobalAction) => void
  gesture: (g: Gesture) => void
}

const UNIT: Size = { width: 10_000, height: 10_000 }

/** A gesture in fractions of the screen, for the accessibility socket, which knows the size itself. */
export function appGesture(g: Gesture): AppGesture {
  const i = gestureInput(g, UNIT) as Extract<StreamInput, { type: "swipe" }>
  const at = { x: i.x / UNIT.width, y: i.y / UNIT.height }
  if (g === "longPress") return { kind: "longPress", ...at }
  return { kind: "swipe", ...at, x2: i.x2 / UNIT.width, y2: i.y2 / UNIT.height }
}

/** Sends the owner's input over the video while there is one, and past it in the text view, which has none. */
export function phoneInput(o: PhoneWays): PhoneInput {
  const press = o.press ?? ((display, code) => devicesInputKey({ display }, { code }))
  const live = o.mirror.status === "live"
  const key = (code: number) => {
    if (!o.stream.send({ type: "key", code })) press(o.display, code).catch(o.failed)
  }
  return {
    key,
    global: (a) => {
      if (o.view === "video" || !live || !o.mirror.global(a)) key(GLOBAL_KEYS[a])
    },
    gesture: (g) => {
      const input = o.stream.size ? gestureInput(g, o.stream.size) : null
      if (input && o.stream.send(input)) return
      if (!live || !o.mirror.gesture(appGesture(g))) o.failed()
    },
  }
}
