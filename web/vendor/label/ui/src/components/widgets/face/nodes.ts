import type { WidgetArtName } from "@popcan/tokens/widget-art"
import type { WidgetFieldDef } from "../schema"
import type { FaceIconName } from "./schema"
import { faceType, measure, type FaceKind, type FaceType } from "./text"

const inks = ["ink", "soft", "mid", "pill", "on", "accent", "say"] as const

export type FaceInk = (typeof inks)[number]
export type FaceRole =
  | FaceInk
  | `p-${FaceInk}`
  | `g-${FaceInk}`
  | "base"
  | "panel"
  | "haze"
  | "cloud"
  | "code-paper"
  | "code-ink"
  | `art-${string}`

export type FaceInks = Record<FaceInk, FaceRole> & { ground: FaceRole }

const set = (prefix: "" | "p-" | "g-", ground: FaceRole): FaceInks =>
  Object.assign(Object.fromEntries(inks.map((role) => [role, `${prefix}${role}`])) as Record<FaceInk, FaceRole>, {
    ground,
  })

export const cardInks = set("", "base")
export const panelInks = set("p-", "panel")
export const glassInks = set("g-", "g-mid")

export interface FaceShape {
  d: string
  fill?: FaceRole
  stroke?: FaceRole
  width?: number
  dash?: string
  opacity?: number
}

export type FaceTapValue =
  | { kind: "check"; id: string; done: boolean }
  | { kind: "count"; delta: number; undo?: boolean }
  | { kind: "choice"; id: string }
  | { kind: "prompt"; text: string }
  | { kind: "item"; id: string }

export type FaceTapTarget =
  | { kind: "action"; action: string; path: string; value?: FaceTapValue; fields?: WidgetFieldDef[] }
  | { kind: "page"; key: string; to: number }
  | { kind: "open"; key: string }
  | { kind: "close"; key: string }

interface Placed {
  x: number
  y: number
  w: number
  h: number
  slot?: string
}

export interface FaceTextNode extends Placed {
  kind: "text"
  value: string
  type: FaceType
  color: FaceRole
  lines: number
  align: "start" | "center" | "end"
  ground?: FaceRole
  tabular?: boolean
}

export interface FaceBoxNode extends Placed {
  kind: "box"
  r: number
  fill?: FaceRole
  border?: FaceRole
}

export interface FaceDrawNode extends Placed {
  kind: "draw"
  shapes: FaceShape[]
  label?: string
  crisp?: boolean
  grid?: number
}

export interface FaceIconNode extends Placed {
  kind: "icon"
  icon: FaceIconName
  color: FaceRole
  turn?: number
  label?: string
}

export interface FaceArtNode extends Placed {
  kind: "art"
  art: WidgetArtName
}

export interface FacePicture {
  src: string
  alt: string
  fx: number
  fy: number
  zoom: number
}

export interface FaceImageNode extends Placed, FacePicture {
  kind: "image"
  r: number
}

export interface FaceGlassNode extends Placed {
  kind: "glass"
  r: number
  behind?: FacePicture & { x: number; y: number; w: number; h: number }
}

export interface FaceTapNode extends Placed {
  kind: "tap"
  label: string
  r: number
  target: FaceTapTarget
  pressed?: boolean
  checked?: boolean
  disabled?: boolean
}

export interface FaceInputNode extends Placed {
  kind: "input"
  label: string
  placeholder?: string
  path: string
  action: string
  ink: FaceRole
  maxLength: number
  button: string
  send: { x: number; w: number; icon: FaceIconName; text?: string }
  to: string
  /** What was typed before, when it could not be sent. */
  text?: string
}

export interface FaceScrollNode extends Placed {
  kind: "scroll"
  label: string
  inner: number
  nodes: FaceNode[]
}

export type FaceNode =
  | FaceTextNode
  | FaceBoxNode
  | FaceDrawNode
  | FaceIconNode
  | FaceArtNode
  | FaceImageNode
  | FaceGlassNode
  | FaceTapNode
  | FaceInputNode
  | FaceScrollNode

export const round = (v: number) => Math.round(v * 100) / 100

interface TextOptions {
  lines?: number
  align?: FaceTextNode["align"]
  type?: FaceType
  ground?: FaceRole
  tabular?: boolean
  slot?: string
}

export function text(
  value: string,
  kind: FaceKind,
  color: FaceRole,
  x: number,
  y: number,
  w: number,
  { lines = 1, align = "start", type = faceType[kind], ...rest }: TextOptions = {},
): FaceTextNode {
  return { kind: "text", value, type, color, x, y, w: Math.max(1, w), h: type.line * lines, lines, align, ...rest }
}

export const box = (
  x: number,
  y: number,
  w: number,
  h: number,
  r: number,
  fill: FaceRole,
  slot?: string,
): FaceBoxNode => ({
  kind: "box",
  x,
  y,
  w,
  h,
  r: Math.min(r, w / 2, h / 2),
  fill,
  ...(slot === undefined ? {} : { slot }),
})

export const icon = (
  name: FaceIconName,
  x: number,
  y: number,
  size: number,
  color: FaceRole,
  more: { turn?: number; label?: string; slot?: string } = {},
): FaceIconNode => ({ kind: "icon", icon: name, x, y, w: size, h: size, color, ...more })

export const draw = (
  x: number,
  y: number,
  w: number,
  h: number,
  shapes: FaceShape[],
  label?: string,
): FaceDrawNode => ({
  kind: "draw",
  x,
  y,
  w,
  h,
  shapes,
  ...(label === undefined ? {} : { label }),
})

export const tap = (
  x: number,
  y: number,
  w: number,
  h: number,
  label: string,
  target: FaceTapTarget,
  more: Partial<Pick<FaceTapNode, "r" | "pressed" | "checked" | "disabled" | "slot">> = {},
): FaceTapNode => ({ kind: "tap", x, y, w, h, label, target, r: 12, ...more })

export const move = <N extends FaceNode>(nodes: readonly N[], dx: number, dy: number): N[] =>
  nodes.map((node) => ({ ...node, x: node.x + dx, y: node.y + dy }))

export const named = <N extends FaceNode>(nodes: readonly N[], name: string): N[] => nodes.map((n) => withSlot(n, name))

const withSlot = <N extends FaceNode>(node: N, name: string): N =>
  node.slot === undefined ? { ...node, slot: name } : node

export function rect(x: number, y: number, w: number, h: number, r: number): string {
  if (w <= 0 || h <= 0) return ""
  const q = Math.min(r, w / 2, h / 2)
  const [a, b, c, d] = [round(x), round(y), round(x + w), round(y + h)]
  if (q <= 0) return `M${a} ${b}H${c}V${d}H${a}Z`
  const p = round(q)
  return `M${round(x + q)} ${b}H${round(x + w - q)}A${p} ${p} 0 0 1 ${c} ${round(y + q)}V${round(y + h - q)}A${p} ${p} 0 0 1 ${round(x + w - q)} ${d}H${round(x + q)}A${p} ${p} 0 0 1 ${a} ${round(y + h - q)}V${round(y + q)}A${p} ${p} 0 0 1 ${round(x + q)} ${b}Z`
}

export function circle(x: number, y: number, r: number): string {
  const q = round(Math.max(0, r))
  return `M${round(x - q)} ${round(y)}a${q} ${q} 0 1 0 ${round(q * 2)} 0a${q} ${q} 0 1 0 ${round(-q * 2)} 0Z`
}

export const widthOf = (value: string, kind: FaceKind) => Math.ceil(measure(value, faceType[kind])) + 3
