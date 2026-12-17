import type { WidgetCodeDef } from "../schema"

export interface FaceLabels {
  empty: string
  undo: string
  add: (step: string, what: string) => string
  goesTo: (who: string) => string
  goesVia: (who: string, skill: string) => string
  sent: string
  hide: string
  opening: string
  revealFailed: string
  timeUp: string
  noTime: string
  days: (days: number, hours: number) => string
  step: (at: number, total: number) => string
  settled: (done: number, total: number) => string
  page: (at: number, total: number) => string
  next: (at: number, total: number) => string
  previous: (at: number, total: number) => string
  more: (count: number) => string
  mapCredit: string
}

export const widgetFaceLabels: FaceLabels = {
  empty: "Nothing here yet",
  undo: "Undo",
  add: (step, what) => `Add ${step}: ${what}`,
  goesTo: (who) => `Goes to ${who}`,
  goesVia: (who, skill) => `Goes to ${who}, with ${skill}`,
  sent: "Sent",
  hide: "Hide",
  opening: "Opening",
  revealFailed: "Try again",
  timeUp: "Time is up",
  noTime: "No time yet",
  days: (days, hours) => `${days} d ${hours} h`,
  step: (at, total) => `${at} of ${total}`,
  settled: (done, total) => `${done} of ${total} settled`,
  page: (at, total) => `${at} of ${total}`,
  next: (at, total) => `Next page, now ${at} of ${total}`,
  previous: (at, total) => `Previous page, now ${at} of ${total}`,
  more: (count) => `${count} more`,
  mapCredit: "© OpenStreetMap",
}

export interface FaceSecret {
  text?: string
  code?: WidgetCodeDef
}

/** What a tap did before the widget was drawn again. Kept by the host, by block path. */
export interface FaceValue {
  done?: Record<string, boolean>
  count?: number
  last?: number
  chosen?: string
  sent?: boolean
  /** Text that was not accepted, put back into the field. */
  text?: string
  secret?: FaceSecret
  opening?: boolean
  failed?: boolean
}

export type FaceValues = Readonly<Record<string, FaceValue>>

export const facePlatforms = {
  web: { tap: 44, pill: 36, paged: false, s: [168, 168], m: [350, 168], l: [350, 350] },
  iphone: { tap: 44, pill: 36, paged: true, s: [158, 158], m: [338, 158], l: [338, 354] },
  android: { tap: 48, pill: 40, paged: false, s: [172, 234], m: [360, 234], l: [360, 359] },
} as const

export type FacePlatform = keyof typeof facePlatforms
export type FaceSize = "s" | "m" | "l"

export interface FaceContext {
  w: number
  h: number
  size: FaceSize
  tap: number
  pill: number
  paged: boolean
  title: string
  labels: FaceLabels
  values: FaceValues
  pages: Readonly<Record<string, number>>
  open: ReadonlySet<string>
  now?: number
}

/** The layout follows the shape of the frame, so a small widget on a wide phone is still drawn well. */
export function sizeOf(asked: FaceSize | "w", w: number, h: number): FaceSize {
  if (h >= 250) return w >= 260 ? "l" : "s"
  if (asked !== "s") return w >= 260 ? "m" : "s"
  return w >= 290 ? "m" : "s"
}
