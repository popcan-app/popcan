import { widgetArt, widgetArtInks } from "@popcan/tokens/widget-art"
import {
  dimArt,
  isWidgetColor,
  widgetArtColors,
  widgetGlass,
  widgetPaletteFrom,
  widgetPalettes,
  widgetPhotoUnknown,
  type WidgetArtColor,
  type WidgetGlass,
  type WidgetInkRole,
  type WidgetScheme,
} from "@popcan/tokens/widgets"
import {
  facePlatforms,
  sizeOf,
  widgetFaceLabels,
  type FaceContext,
} from "../vendor/label/ui/src/components/widgets/face/context"
import { layoutFace, type FaceInput } from "../vendor/label/ui/src/components/widgets/face/engine"
import { faceIconPath } from "../vendor/label/ui/src/components/widgets/face/icons"
import { faceInput } from "../vendor/label/ui/src/components/widgets/face/input"
import type { FaceNode, FacePicture, FaceRole } from "../vendor/label/ui/src/components/widgets/face/nodes"
import type { FaceButtonDef, FaceRowDef, WidgetFaceDef } from "../vendor/label/ui/src/components/widgets/face/schema"
import { faceBlockTypes } from "../vendor/label/ui/src/components/widgets/face/schema"
import type { WidgetBlock, WidgetDefinition } from "../vendor/label/ui/src/components/widgets/schema"

export interface SceneShape {
  d: string
  fill?: string
  stroke?: string
  width?: number
  dash?: number[]
  opacity?: number
  evenOdd?: boolean
}

export interface ScenePicture {
  src: string
  fx: number
  fy: number
  zoom: number
}

interface Placed {
  x: number
  y: number
  w: number
  h: number
}

export type SceneNode = Placed &
  (
    | {
        kind: "text"
        value: string
        size: number
        line: number
        weight: number
        track: number
        color: string
        lines: number
        align: "start" | "center" | "end"
        tabular?: boolean
      }
    | { kind: "box"; r: number; fill?: string; border?: string }
    | { kind: "paths"; vw: number; vh: number; crisp?: boolean; turn?: number; shapes: SceneShape[] }
    | { kind: "image"; r: number; fill: string; dim: number; picture: ScenePicture }
    | { kind: "glass"; r: number; fill: string; alpha: number; dim: number; behind?: ScenePicture & Placed }
    | { kind: "scroll"; nodes: SceneNode[] }
  )

export interface Scene {
  w: number
  h: number
  fill: string
  nodes: SceneNode[]
}

export interface SceneRequest {
  widget: WidgetDefinition
  platform: "android" | "ios"
  size: "s" | "m" | "l"
  theme: "light" | "dark"
  now: number
}

const promptPad = { start: 14, end: 8, size: 15, line: 20 }

/** A widget of classic blocks has no face; its words, rows and buttons are laid out as one. */
export function classicFace(widget: WidgetDefinition): FaceInput {
  const face: WidgetFaceDef = { palette: "white" }
  const rows: FaceRowDef[] = []
  const buttons: FaceButtonDef[] = []
  const words: string[] = []
  const press = (label: string, action: string) => buttons.push({ label, action, quiet: buttons.length > 0 })
  const visit = (blocks: readonly WidgetBlock[]) => {
    for (const b of blocks) {
      switch (b.type) {
        case "row":
          visit(b.blocks)
          break
        case "text":
          words.push(b.text)
          break
        case "caption":
          words.push(b.detail ? `${b.title}. ${b.detail}` : b.title)
          break
        case "stat": {
          const value = b.unit ? `${b.value} ${b.unit}` : b.value
          if (face.big === undefined) {
            face.big = value
            if (b.caption ?? b.delta) words.push([b.delta, b.caption].filter(Boolean).join(" · "))
          } else rows.push({ title: b.caption ?? b.delta ?? value, value })
          break
        }
        case "progress":
        case "tier":
        case "ring": {
          const part = Math.max(0, Math.min(1, b.value / (b.max || 100)))
          rows.push({
            title: b.type === "tier" ? b.name : b.label,
            value: `${Math.round(part * 100)}%`,
            progress: part,
          })
          break
        }
        case "list":
          for (const i of b.items)
            rows.push({
              title: i.title,
              ...(i.detail ? { detail: i.detail } : {}),
              ...((i.value ?? i.statusLabel) ? { value: i.value ?? i.statusLabel ?? "" } : {}),
              ...(i.image ? { image: i.image } : {}),
            })
          break
        case "chart":
          if (!face.picture && b.kind !== "stacked-bar" && b.values.length > 1) {
            const low = Math.min(0, ...b.values)
            face.picture = {
              kind: "figure",
              figure: b.kind === "bar" ? "bars" : "curve",
              label: b.label,
              values: b.values.slice(-96).map((v) => v - low),
            }
          }
          break
        case "image":
          if (!face.picture) face.picture = { kind: "photo", src: b.src, alt: b.alt }
          break
        case "code":
          if (!face.code) {
            const { type: _, ...code } = b
            face.code = code
            face.layout = "code"
          }
          break
        case "button":
          press(b.label, b.action)
          break
        case "cta":
          words.push(b.text)
          press(b.label, b.action)
          break
        case "shortcuts":
          for (const i of b.items) press(i.label, i.action)
          break
        case "gallery":
          for (const i of b.items) rows.push({ title: i.label, ...(i.src ? { image: i.src } : {}) })
          break
        case "wallet":
          rows.push({
            title: b.pass.name,
            ...(b.pass.subtitle ? { detail: b.pass.subtitle } : {}),
            ...(b.pass.balance ? { value: [b.pass.balance, b.pass.unit].filter(Boolean).join(" ") } : {}),
          })
          break
        default:
          break
      }
    }
  }
  visit(widget.blocks)
  if (face.big === undefined) face.title = widget.title
  else face.label = widget.title
  if (words.length > 0) face.detail = words.join(" · ")
  if (rows.length > 0) face.rows = rows.slice(0, 12)
  if (buttons.length > 0) face.buttons = buttons.slice(0, 2)
  return { face, blocks: [] }
}

function inputOf(widget: WidgetDefinition): FaceInput {
  const own = widget.face ?? widget.blocks.some((b) => (faceBlockTypes as readonly string[]).includes(b.type))
  return own ? faceInput(widget) : classicFace(widget)
}

function colors(face: WidgetFaceDef, dark: boolean): { scheme: WidgetScheme; glass: WidgetGlass } {
  const named = (face.palette && widgetPalettes[face.palette]) || widgetPalettes.paper
  const palette = (face.color && isWidgetColor(face.color) && widgetPaletteFrom(face.color)) || named
  const photo = face.picture?.kind === "photo" ? face.picture : undefined
  return {
    scheme: dark ? palette.dark : palette.light,
    glass: widgetGlass(
      photo?.light && photo.dark && photo.average
        ? { light: photo.light, dark: photo.dark, average: photo.average }
        : widgetPhotoUnknown,
    ),
  }
}

const picture = ({ src, fx, fy, zoom }: FacePicture): ScenePicture => ({ src, fx, fy, zoom })

export function sceneOf({ widget, platform, size, theme, now }: SceneRequest): Scene {
  const device = facePlatforms[platform === "ios" ? "iphone" : "android"]
  const [w, h] = device[size]
  const dark = theme === "dark"
  const input = inputOf(widget)
  const { scheme, glass } = colors(input.face, dark)
  const dim = dark ? 0.82 : 1

  const color = (role: FaceRole): string => {
    if (role === "code-paper") return "#ffffff"
    if (role === "code-ink") return "#000000"
    if (role.startsWith("art-")) {
      const hex = widgetArtColors[role.slice(4) as WidgetArtColor]
      return dark ? dimArt(hex) : hex
    }
    if (role.startsWith("p-")) return scheme.onPanel[role.slice(2) as WidgetInkRole]
    if (role.startsWith("g-")) return glass[role.slice(2) as WidgetInkRole]
    return scheme[role as WidgetInkRole | "base" | "panel" | "haze" | "cloud"]
  }

  const draw = (nodes: readonly FaceNode[]): SceneNode[] =>
    nodes.flatMap((n): SceneNode[] => {
      const at = { x: n.x, y: n.y, w: n.w, h: n.h }
      switch (n.kind) {
        case "text":
          return [
            {
              kind: "text",
              ...at,
              value: n.value,
              size: n.type.size,
              line: n.type.line,
              weight: n.type.weight,
              track: n.type.track,
              color: color(n.color),
              lines: n.lines,
              align: n.align,
              ...(n.tabular ? { tabular: true } : {}),
            },
          ]
        case "box":
          return [
            {
              kind: "box",
              ...at,
              r: n.r,
              ...(n.fill ? { fill: color(n.fill) } : {}),
              ...(n.border ? { border: color(n.border) } : {}),
            },
          ]
        case "draw":
          return [
            {
              kind: "paths",
              ...at,
              vw: n.grid ?? Math.max(1, n.w),
              vh: n.grid ?? Math.max(1, n.h),
              ...(n.crisp ? { crisp: true } : {}),
              shapes: n.shapes.map((s) => ({
                d: s.d,
                ...(s.fill ? { fill: color(s.fill) } : {}),
                ...(s.stroke ? { stroke: color(s.stroke), width: s.width ?? 1 } : {}),
                ...(s.dash ? { dash: s.dash.split(/[\s,]+/).map(Number) } : {}),
                ...(s.opacity === undefined ? {} : { opacity: s.opacity }),
              })),
            },
          ]
        case "icon":
          return [
            {
              kind: "paths",
              ...at,
              vw: 256,
              vh: 256,
              ...(n.turn ? { turn: n.turn } : {}),
              shapes: [{ d: faceIconPath(n.icon), fill: color(n.color) }],
            },
          ]
        case "art": {
          const art = widgetArt[n.art]
          return [
            {
              kind: "paths",
              ...at,
              vw: art.w,
              vh: art.h,
              shapes: art.layers.map(([ink, d]) => ({
                d,
                fill: dimmed(widgetArtInks[ink] ?? "#000000", dim),
                evenOdd: true,
              })),
            },
          ]
        }
        case "image":
          return [{ kind: "image", ...at, r: n.r, fill: color("mid"), dim, picture: picture(n) }]
        case "glass":
          return [
            {
              kind: "glass",
              ...at,
              r: n.r,
              fill: glass.tint,
              alpha: Math.round(glass.alpha * 100) / 100,
              dim,
              ...(n.behind
                ? { behind: { ...picture(n.behind), x: n.behind.x, y: n.behind.y, w: n.behind.w, h: n.behind.h } }
                : {}),
            },
          ]
        case "input":
          return [
            {
              kind: "text",
              x: n.x + promptPad.start,
              y: n.y + (n.h - promptPad.line) / 2,
              w: Math.max(1, n.send.x - promptPad.start - promptPad.end),
              h: promptPad.line,
              value: n.placeholder ?? n.label,
              size: promptPad.size,
              line: promptPad.line,
              weight: 400,
              track: 0,
              color: color(n.ink),
              lines: 1,
              align: "start",
            },
          ]
        case "scroll":
          return [{ kind: "scroll", ...at, nodes: draw(n.nodes) }]
        default:
          return []
      }
    })

  const context: FaceContext = {
    w,
    h,
    size: sizeOf(size, w, h),
    tap: device.tap,
    pill: device.pill,
    paged: device.paged,
    title: widget.title,
    labels: widgetFaceLabels,
    values: {},
    pages: {},
    open: new Set(),
    now,
  }
  return { w, h, fill: color("base"), nodes: draw(layoutFace(input, context)) }
}

function dimmed(hex: string, by: number): string {
  if (by === 1) return hex
  return `#${[1, 3, 5]
    .map((i) =>
      Math.round(Number.parseInt(hex.slice(i, i + 2), 16) * by)
        .toString(16)
        .padStart(2, "0"),
    )
    .join("")}`
}
