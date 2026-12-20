import { widgetArt, type WidgetArtName } from "@popcan/tokens/widget-art"
import { barcodePath, matrixPath } from "../code-matrix"
import type { WidgetCodeDef } from "../schema"
import { blockHeight, blockNodes, listNodes, pill, revealLabel, type Line } from "./blocks"
import type { FaceContext } from "./context"
import { figureLimit, figureNodes, flatFigures, fullFigures } from "./figures"
import { mapNodes } from "./map"
import {
  box,
  cardInks,
  circle,
  draw,
  glassInks,
  icon,
  move,
  named,
  panelInks,
  rect,
  tap,
  text,
  widthOf,
  type FaceInks,
  type FaceNode,
  type FaceTapTarget,
} from "./nodes"
import { cartonPrints, sceneNodes, stampNodes, stickerInks, stickerNodes } from "./scenes"
import type {
  FaceArtDef,
  FaceButtonDef,
  FaceDrawDef,
  FaceFigureDef,
  FaceIconDef,
  FaceImageDef,
  FaceImagesDef,
  FaceMapDef,
  FacePhotoDef,
  FaceRowDef,
  FaceShow,
  FaceWords,
  WidgetFaceBlock,
  WidgetFaceDef,
} from "./schema"
import { faceDrawGrid } from "./schema"
import { countLines, faceType, measure, type FaceKind } from "./text"

const pad = 16
const secretRoom = 90

interface Face extends FaceWords {
  layout?: WidgetFaceDef["layout"]
  alert?: boolean
  picture?: WidgetFaceDef["picture"]
  rows: FaceRowDef[]
  rowsTitle?: string
  empty?: string
  hasRows: boolean
  buttons: Press[]
  show?: FaceShow
  block?: { def: WidgetFaceBlock; path: string }
  blocks: { def: WidgetFaceBlock; path: string }[]
}

interface Press {
  label: string
  short?: string
  icon?: FaceButtonDef["icon"]
  quiet?: boolean
  least?: number
  target: FaceTapTarget
}

const pressOf = (b: FaceButtonDef, path: string): Press => ({
  label: b.label,
  ...(b.short === undefined ? {} : { short: b.short }),
  ...(b.icon === undefined ? {} : { icon: b.icon }),
  ...(b.quiet === undefined ? {} : { quiet: b.quiet }),
  target: { kind: "action", action: b.action, path, ...(b.fields ? { fields: b.fields } : {}) },
})

const withPath = (row: FaceRowDef, path: string): Placed => ({ ...row, path })

function pick(face: WidgetFaceDef, blocks: Face["blocks"], c: FaceContext): Face {
  const own = face[c.size] ?? {}
  const rowsFrom = own.rows ? `face.${c.size}` : "face"
  const rows = own.rows ?? face.rows
  const at = own.buttons ? `face.${c.size}` : "face"
  const buttons = (own.buttons ?? face.buttons ?? []).map((b, i) => pressOf(b, `${at}.buttons.${i}`))
  const word = (key: keyof FaceWords) =>
    own[key] ?? (c.size === "s" && own.title && key === "big" ? undefined : face[key])
  const out: Face = {
    ...(face.layout ? { layout: face.layout } : {}),
    ...(face.picture ? { picture: face.picture } : {}),
    ...(face.alert ? { alert: true } : {}),
    ...(face.rowsTitle ? { rowsTitle: face.rowsTitle } : {}),
    ...(face.empty ? { empty: face.empty } : {}),
    ...(own.show ? { show: own.show } : {}),
    rows: (rows ?? []).map((r, i) => withPath(r, `${rowsFrom}.rows.${i}`)),
    hasRows: rows !== undefined,
    buttons,
    blocks,
  }
  for (const key of ["label", "big", "title", "detail", "note"] as const) {
    const value = word(key)
    if (value !== undefined) out[key] = value
  }
  if (out.big === undefined && out.title === undefined) out.title = c.title
  const [first] = blocks
  if (first?.def.type === "reveal" && c.size === "m" && out.picture && out.show !== "block") {
    const { def, path } = first
    const state = c.values[path]
    const open = c.open.has(path)
    const secret = open ? state?.secret?.text : undefined
    out.buttons = [
      {
        label: secret ?? revealLabel(def, state, c),
        least: Math.max(secretRoom, Math.ceil(measure(def.button, faceType.row))),
        icon: def.shape === "code" ? ("qr-code" as const) : ("eye" as const),
        target: secret === undefined ? { kind: "open" as const, key: path } : { kind: "close" as const, key: path },
      },
      ...buttons,
    ].slice(0, 2)
    out.blocks = blocks.slice(1)
  }
  if (out.blocks[0]) out.block = out.blocks[0]
  return out
}

interface Head {
  nodes: FaceNode[]
  h: number
  w: number
}

interface HeadOptions {
  bare?: boolean
  kinds?: readonly FaceKind[]
}

/** Picks the largest words that fit: size, lines and whether the small lines stay. */
export function head(
  d: FaceWords & { alert?: boolean },
  k: FaceInks,
  w: number,
  max: number,
  c: FaceContext,
  o: HeadOptions = {},
): Head {
  const main = d.big ?? d.title ?? ""
  const tall = c.size === "l" || c.h > 200
  const kinds =
    o.kinds ?? (c.size === "s" && o.bare ? (["big", "title"] as const) : (["hero", "big", "title"] as const))
  const options: (readonly [FaceKind, number])[] =
    d.big !== undefined
      ? [...kinds.map((x) => [x, 1] as const), ["title", 2], ["row", 2]]
      : [
          ...(c.size === "l" && main.length < 46
            ? ([
                ["big", 1],
                ["title", 1],
                ["big", 2],
              ] as const)
            : ([["title", 1]] as const)),
          ["title", 2],
          ...(tall ? ([["title", 3]] as const) : []),
          ["row", 3],
        ]
  const sub = o.bare ? undefined : (d.detail ?? (d.big !== undefined ? d.title : undefined))
  const label = d.label
  const wants = sub ? countLines(sub, faceType.label, w) : 0
  const subs: (readonly [number, number])[] = sub
    ? [...(wants <= (c.size === "l" ? 3 : 2) ? [[wants, 0] as const] : []), [2, 1.6], [1, 2.2], [0, 3]]
    : [[0, 0]]
  let best: { cost: number; kind: FaceKind; n: number; sn: number; lab: boolean; h: number } | undefined
  for (const lab of label ? [true, false] : [false])
    options.forEach(([kind, most], i) => {
      for (const [sn, sc] of subs) {
        const need = countLines(main, faceType[kind], w)
        const n = Math.min(need, most)
        const h = (lab ? 20 : 0) + n * faceType[kind].line + (sn ? sn * 20 + 1 : 0)
        const cost = i + sc + (need > n ? 8 + need - n : 0) + (label && !lab ? 6 : 0) + (h > max ? 100 + h - max : 0)
        if (!best || cost < best.cost) best = { cost, kind, n, sn, lab, h }
      }
    })
  if (!best) return { nodes: [], h: 0, w: 0 }
  const { kind, n, sn, lab, h } = best
  const nodes: FaceNode[] = []
  let y = 0
  if (lab && label) {
    nodes.push(text(label, d.alert ? "row" : "label", d.alert ? k.say : k.soft, 0, 0, w))
    y = 20
  }
  nodes.push(text(main, kind, k.ink, 0, y, w, { lines: n }))
  y += n * faceType[kind].line + 1
  if (sn && sub) nodes.push(text(sub, "label", k.soft, 0, y, w, { lines: sn }))
  const used = n > 1 ? w : Math.min(w, measure(main, faceType[kind]) + 2)
  return { nodes, h, w: Math.max(used, lab && label ? Math.min(w, measure(label, faceType.label)) : 0) }
}

const natural = (b: Press, short = false) =>
  Math.max(
    48,
    Math.max(b.least ?? 0, Math.ceil(measure(short ? (b.short ?? b.label) : b.label, faceType.row))) +
      34 +
      (b.icon ? 24 : 0),
  )

function button(c: FaceContext, k: FaceInks, b: Press, x: number, y: number, w: number): FaceNode[] {
  const label = natural(b) <= w + 1 ? b.label : (b.short ?? b.label)
  return pill(c, x, y, w, label, b.target, b.quiet ? { fill: k.mid, ink: k.ink } : { fill: k.pill, ink: k.on }, {
    ...(b.icon === undefined ? {} : { icon: b.icon }),
    name: b.label,
  })
}

/** One or two buttons in a line. The second one goes when there is no room for both. */
function buttonLine(
  c: FaceContext,
  k: FaceInks,
  list: readonly Press[],
  y: number,
  x: number,
  w: number,
  fill = false,
): FaceNode[] {
  const [a, b] = list
  if (!a) return []
  if (b) {
    for (const short of [false, true]) {
      const [wa, wb] = [natural(a, short), natural(b, short)]
      if (wa + wb + 8 > w) continue
      const spare = fill ? (w - 8 - wa - wb) / 2 : 0
      return [...button(c, k, a, x, y, wa + spare), ...button(c, k, b, x + wa + spare + 8, y, wb + spare)]
    }
    const equal = (w - 8) / 2
    const bare = (p: Press) => Math.ceil(measure(p.short ?? p.label, faceType.row)) + 20
    if (bare(a) <= equal && bare(b) <= equal)
      return [
        ...button(c, k, { ...a, label: a.short ?? a.label }, x, y, equal),
        ...button(c, k, { ...b, label: b.short ?? b.label }, x + equal + 8, y, equal),
      ]
  }
  const least = Math.min(natural(a), Math.max(c.tap, natural(a, true)))
  return button(c, k, a, x, y, fill ? w : natural(a) <= w ? natural(a) : Math.min(w, Math.max(least, c.tap)))
}

export const rowHeight = (r: FaceRowDef, c: FaceContext) =>
  Math.max(
    r.action ? c.tap : 0,
    r.image ? 52 : r.progress !== undefined ? 36 : r.detail || r.tag || r.initials ? 44 : 32,
  )

type Placed = FaceRowDef & { path?: string }

const tagWidth = (rows: readonly FaceRowDef[]) =>
  Math.min(96, Math.max(0, ...rows.map((r) => (r.tag ? Math.max(54, widthOf(r.tag, "row") + 14) : 0))))

function rowNodes(r: Placed, w: number, h: number, tw: number, k: FaceInks): FaceNode[] {
  const out: FaceNode[] = []
  const bar = r.progress !== undefined
  const mid = (bar ? h - 9 : h) / 2
  let x = 0
  if (r.image) {
    out.push({ kind: "image", x: 0, y: mid - 20, w: 40, h: 40, r: 11, src: r.image, alt: "", fx: 50, fy: 50, zoom: 1 })
    x = 51
  } else if (r.done !== undefined) {
    if (r.done) out.push(box(0, mid - 10, 20, 20, 10, k.pill), icon("check", 4, mid - 6, 12, k.on))
    else out.push(draw(0, mid - 10, 20, 20, [{ d: circle(10, 10, 9), stroke: k.soft, width: 2 }]))
    x = 30
  } else if (r.initials) {
    const [fill, ink] = r.strong ? [k.pill, k.on] : [k.mid, k.ink]
    out.push(
      box(0, mid - 17, 34, 34, 17, fill),
      text(r.initials, "strong", ink, 0, mid - 8.5, 34, { align: "center", ground: fill }),
    )
    x = 45
  } else if (r.tag) {
    const [fill, ink] = r.strong ? [k.pill, k.on] : [k.mid, k.ink]
    out.push(
      box(0, mid - 14, tw, 28, 10, fill),
      text(r.tag, "row", ink, 4, mid - 10, tw - 8, { align: "center", ground: fill }),
    )
    x = tw + 11
  } else if (r.icon) {
    out.push(icon(r.icon, 0, mid - 10, 20, r.strong ? k.accent : k.ink))
    x = 30
  }
  const vw = r.value ? Math.min(widthOf(r.value, "row"), w * 0.46) : 0
  const room = w - x - vw - (vw ? 10 : 0)
  const ink = r.off ? k.soft : k.ink
  const title = r.short && measure(r.title, faceType[r.detail ? "row" : "label"]) > room ? r.short : r.title
  if (r.detail) out.push(text(title, "row", ink, x, mid - 19, room), text(r.detail, "small", k.soft, x, mid + 1, room))
  else out.push(text(title, r.strong ? "row" : "label", ink, x, mid - 10, room))
  if (r.value) out.push(text(r.value, "row", r.strong ? k.say : k.ink, w - vw, mid - 10, vw, { align: "end" }))
  if (r.progress !== undefined)
    out.push(
      draw(0, mid + 12, w, 5, [
        { d: rect(0, 0, w, 5, 2.5), fill: k.mid },
        { d: rect(0, 0, r.progress > 0 ? Math.max(5, w * r.progress) : 0, 5, 2.5), fill: r.strong ? k.accent : k.soft },
      ]),
    )
  if (r.action) out.push(tap(0, 0, w, h, r.title, { kind: "action", action: r.action, path: r.path ?? "face.rows" }))
  return out
}

const rowLines = (rows: readonly Placed[], k: FaceInks, c: FaceContext): Line[] => {
  const tw = tagWidth(rows)
  return rows.map((r, i) => {
    const h = rowHeight(r, c)
    return { key: String(i), h, draw: (w) => rowNodes(r, w, h, tw, k) }
  })
}

const sumRows = (rows: readonly FaceRowDef[], c: FaceContext) => rows.reduce((sum, r) => sum + rowHeight(r, c), 0)

function rowsBody(d: Face, w: number, h: number, k: FaceInks, c: FaceContext): FaceNode[] {
  const top = d.rowsTitle ? 26 : 0
  const out: FaceNode[] = []
  const lines = rowLines(d.rows, k, c)
  let used = 0
  let shown = 0
  for (const l of lines) {
    if (used + l.h > h - top + 0.5) break
    used += l.h
    shown += 1
  }
  const left = lines.length - shown
  if (d.rowsTitle) {
    const more = left > 0 ? c.labels.more(left) : ""
    const mw = more ? widthOf(more, "small") : 0
    out.push(text(d.rowsTitle, "row", k.ink, 0, 2, w - mw - 8))
    if (more) out.push(text(more, "small", k.soft, w - mw, 4, mw, { align: "end" }))
  }
  if (lines.length === 0)
    return [
      ...out,
      text(d.empty ?? c.labels.empty, "label", k.soft, 0, top + Math.max(0, (h - top - 20) / 2), w, {
        align: "center",
      }),
    ]
  if (shown > 0 && !lines.slice(shown).some((_, i) => d.rows[shown + i]?.action))
    return [
      ...out,
      ...move(listNodes(lines.slice(0, shown), w, h - top, "face.rows", d.rowsTitle ?? c.title, k, c), 0, top),
    ]
  return [...out, ...move(listNodes(lines, w, h - top, "face.rows", d.rowsTitle ?? c.title, k, c), 0, top)]
}

const slot = (name: string, nodes: FaceNode[]): FaceNode[] => named(nodes, name)

const isBust = (name: WidgetArtName) => name.startsWith("dog-")

function artNodes(
  def: FaceArtDef,
  at: { w: number; h: number; right: number; bottom: number; card: FaceContext },
): FaceNode[] {
  const art = widgetArt[def.art]
  const w = Math.min(at.w, (at.h * art.w) / art.h)
  const h = (w * art.h) / art.w
  if (w < 24) return []
  return slot("picture", [
    { kind: "art", art: def.art, x: at.card.w - at.right - w, y: at.card.h - at.bottom - h, w, h },
  ])
}

const floor = (c: FaceContext, h: number, y: number) => box(0, y, c.w, h + 2, 0, "panel")

type Picture = FaceFigureDef | FaceIconDef | FaceArtDef | FaceDrawDef
type Mark = FaceIconDef | FaceDrawDef

const isMark = (p: Face["picture"]): p is Mark => p?.kind === "icon" || p?.kind === "draw"

const isInset = (p: Face["picture"]): p is Picture => p?.kind === "figure" || p?.kind === "art" || isMark(p)

const isFull = (p: Face["picture"]) => p?.kind === "figure" && fullFigures.has(p.figure)

function bigIcon(def: Mark, x: number, y: number, size: number): FaceNode[] {
  if (size < 24) return []
  if (def.kind === "icon") return slot("picture", [icon(def.icon, x, y, size, cardInks[def.tone ?? "accent"])])
  const shapes = def.shapes.map((s) => ({
    d: s.d,
    ...(s.fill ? { fill: cardInks[s.fill] } : {}),
    ...(s.stroke ? { stroke: cardInks[s.stroke], width: s.width ?? 12 } : {}),
  }))
  return slot("picture", [{ ...draw(x, y, size, size, shapes, def.label), grid: faceDrawGrid }])
}

function figureIn(def: FaceFigureDef, x: number, y: number, w: number, h: number, full: boolean): FaceNode[] {
  const limit = full ? h : Math.min(h, figureLimit[def.figure] ?? 240)
  return slot("picture", move(figureNodes(def, { w, h: limit, full }, cardInks), x, y + (h - limit)))
}

const scaled = (d: string, sx: number, sy: number) =>
  d.replace(/M([\d.]+) ([\d.]+)h([\d.]+)v1h-([\d.]+)z/g, (_, a: string, b: string, l: string) => {
    const [x0, y0, x1, y1] = [Number(a) * sx, Number(b) * sy, (Number(a) + Number(l)) * sx, (Number(b) + 1) * sy]
    return `M${x0.toFixed(2)} ${y0.toFixed(2)}H${x1.toFixed(2)}V${y1.toFixed(2)}H${x0.toFixed(2)}z`
  })

function codeArt(code: WidgetCodeDef, x: number, y: number, w: number, h: number): FaceNode {
  if (code.kind === "qr") {
    const shape = matrixPath(code.modules.map((row) => Array.from(row, (char) => char === "1")))
    const u = Math.min(w, h) / Math.max(1, shape.size)
    const size = u * shape.size
    return {
      ...draw(
        x + (w - size) / 2,
        y + (h - size) / 2,
        size,
        size,
        [{ d: scaled(shape.d, u, u), fill: "code-ink" }],
        code.label,
      ),
      crisp: true,
    }
  }
  const shape = barcodePath(code.bars)
  return {
    ...draw(x, y, w, h, [{ d: scaled(shape.d, w / Math.max(1, shape.width), h), fill: "code-ink" }], code.label),
    crisp: true,
  }
}

function codeCard(code: WidgetCodeDef, d: FaceWords, c: FaceContext, close?: string): FaceNode[] {
  const out: FaceNode[] = [box(0, 0, c.w, c.h, 0, "code-paper")]
  const title = d.title ?? d.big ?? c.title
  const ink = "code-ink"
  const on = { ground: "code-paper" as const }
  const words = (x: number, y: number, w: number, align: "start" | "center") => {
    const list: FaceNode[] = []
    let at = y
    if (d.label) {
      list.push(text(d.label, "label", ink, x, at, w, { align, ...on }))
      at += 20
    }
    const kind = widthOf(title, "title") <= w ? "title" : "row"
    list.push(text(title, kind, ink, x, at, w, { align, ...on }))
    at += faceType[kind].line
    if (code.caption) list.push(text(code.caption, "small", ink, x, at + 2, w, { align, ...on }))
    return list
  }
  const lines = (d.label ? 20 : 0) + 24 + (code.caption ? 19 : 0)
  if (code.kind === "qr" && c.size === "m") {
    const q = c.h - 32
    out.push(codeArt(code, 16, 16, Math.min(q, c.w * 0.55), q))
    const x = 16 + Math.min(q, c.w * 0.55) + 20
    out.push(...words(x, (c.h - lines) / 2, c.w - x - 16, "start"))
  } else if (code.kind === "qr" && c.size === "s" && c.h < 200) out.push(codeArt(code, 16, 16, c.w - 32, c.h - 32))
  else {
    const side = code.kind === "qr" ? 24 : c.size === "s" ? 14 : 24
    const thin = c.size === "s" && code.kind !== "qr"
    const foot = thin ? 24 : lines
    const top = c.size === "l" ? 28 : 18
    out.push(codeArt(code, side, top, c.w - side * 2, c.h - top - foot - (c.size === "l" ? 40 : 26)))
    const y = c.h - foot - (c.size === "l" ? 24 : 16)
    if (thin) out.push(text(code.caption ?? title, "row", ink, 14, y + 2, c.w - 28, { align: "center", ...on }))
    else out.push(...words(20, y, c.w - 40, "center"))
  }
  if (close) out.push(tap(0, 0, c.w, c.h, c.labels.hide, { kind: "close", key: close }, { r: 28 }))
  return out
}

function wordCard(value: string, d: FaceWords, c: FaceContext, close: string): FaceNode[] {
  const w = c.w - 32
  const on = { ground: "code-paper" as const, align: "center" as const }
  const room = c.h - 32 - 26
  const kind =
    (["big", "title", "row", "small"] as const).find(
      (x) => countLines(value, faceType[x], w) * faceType[x].line <= room,
    ) ?? "small"
  const lines = Math.min(countLines(value, faceType[kind], w), Math.floor(room / faceType[kind].line))
  const h = lines * faceType[kind].line
  const y = (c.h - h - 26) / 2
  return [
    box(0, 0, c.w, c.h, 0, "code-paper"),
    text(d.title ?? d.big ?? c.title, "label", "code-ink", pad, y, w, on),
    text(value, kind, "code-ink", pad, y + 26, w, { ...on, lines }),
    tap(0, 0, c.w, c.h, c.labels.hide, { kind: "close", key: close }, { r: 28 }),
  ]
}

function tiles(d: Face, c: FaceContext): FaceNode[] {
  const gap = 8
  const edge = 10
  const withHead = c.size === "l" && (d.label !== undefined || d.detail !== undefined || d.big !== undefined)
  const foot = withHead ? 60 : 0
  const columns = c.size === "s" ? 1 : 2
  const height = c.h - edge * 2 - foot
  const most = Math.max(1, Math.floor((height + gap) / ((c.size === "l" ? 64 : c.tap + 6) + gap)))
  const rows = Math.min(Math.ceil(d.rows.length / columns), most)
  const shown = d.rows.slice(0, rows * columns)
  const [tw, th] = [(c.w - edge * 2 - gap * (columns - 1)) / columns, (height - gap * (rows - 1)) / Math.max(1, rows)]
  const out: FaceNode[] = []
  shown.forEach((r: Placed, i) => {
    const alone = columns === 2 && i === shown.length - 1 && i % 2 === 0
    const [x, y] = [edge + (i % columns) * (tw + gap), edge + Math.floor(i / columns) * (th + gap)]
    const w = alone ? tw * 2 + gap : tw
    const hot = r.strong ?? false
    const [fill, ink, soft] = hot ? (["pill", "on", "on"] as const) : (["panel", "p-ink", "p-soft"] as const)
    const lead = r.icon ? 40 : 14
    const detail = r.detail ?? r.value
    const two = detail !== undefined && th >= 52
    const tall = th >= 84 && r.icon !== undefined
    out.push(box(x, y, w, th, 20, fill))
    const room = tall ? w - 28 : w - lead - 12
    const title = r.short && widthOf(r.title, "row") > room ? r.short : r.title
    if (tall && r.icon) {
      out.push(icon(r.icon, x + 14, y + 14, 24, ink))
      out.push(text(title, "row", ink, x + 14, y + th - (two ? 49 : 32), room, { ground: fill }))
      if (two && detail) out.push(text(detail, "small", soft, x + 14, y + th - 28, room, { ground: fill }))
    } else {
      if (r.icon) out.push(icon(r.icon, x + 13, y + th / 2 - 10, 20, ink))
      out.push(text(title, "row", ink, x + lead, y + th / 2 - (two ? 19 : 10), room, { ground: fill }))
      if (two && detail) out.push(text(detail, "small", soft, x + lead, y + th / 2 + 1, room, { ground: fill }))
    }
    if (r.action)
      out.push(tap(x, y, w, th, r.title, { kind: "action", action: r.action, path: r.path ?? "face.rows" }, { r: 20 }))
  })
  if (shown.length === 0) return plainHead(d, c)
  if (withHead) {
    const h = head({ ...d, ...(d.detail === undefined ? {} : {}) }, cardInks, c.w - 32, foot - 14, c, {
      bare: true,
      kinds: ["title"],
    })
    out.push(...slot("head", move(h.nodes, pad, c.h - foot + 2)))
  }
  return slotTiles(out)
}

const slotTiles = (nodes: FaceNode[]) => slot("panel", nodes)

const plainHead = (d: Face, c: FaceContext): FaceNode[] =>
  slot("head", move(head(d, cardInks, c.w - 32, c.h - 32, c).nodes, pad, pad))

type Mode = "picture" | "block" | "rows" | "buttons" | "text"

function modeOf(d: Face, c: FaceContext): Mode {
  const can: Record<Mode, boolean> = {
    picture: d.picture !== undefined,
    block: d.block !== undefined,
    rows: d.hasRows,
    buttons: d.buttons.length > 0,
    text: true,
  }
  if (d.show && can[d.show]) return d.show
  if (d.layout === "plain") return can.picture ? "picture" : can.buttons ? "buttons" : "text"
  if (d.layout === "side" && c.size !== "s")
    return can.block ? "block" : can.rows ? "rows" : can.picture ? "picture" : "text"
  if (can.block) return "block"
  if (can.picture) return "picture"
  return c.size === "s" ? (can.buttons ? "buttons" : can.rows ? "rows" : "text") : can.rows ? "rows" : "text"
}

const onTop = (h: Head) => slot("head", move(h.nodes, pad, pad))

function small(d: Face, c: FaceContext): FaceNode[] {
  const mode = modeOf(d, c)
  const w = c.w - 32
  const tall = c.h > 200
  const inner = c.h - 32
  const k = cardInks
  const picture = d.picture
  if (mode === "block" && d.block) {
    const { def, path } = d.block
    const need = blockHeight(def, w, c)
    const line =
      def.type === "counter"
        ? c.tap + 34
        : def.type === "prompt"
          ? c.tap + 19
          : def.type === "timer"
            ? 60
            : def.type === "split"
              ? 48
              : c.tap
    const most =
      def.type === "choice" || def.type === "check" || def.type === "scroll"
        ? c.tap * (tall ? 3 : Math.min(2, Math.floor((inner - 26) / c.tap)))
        : def.type === "heatmap"
          ? inner - 50
          : line + (tall ? 24 : 0)
    const h = Math.min(most, Math.max(line, need.want))
    const hd = head(d, k, w, inner - h - 2, c, { bare: !tall })
    return [
      ...onTop(hd),
      ...slot(
        "block",
        move(blockNodes(def, path, { w, h, small: true }, k, c), pad, c.h - pad - h + (def.type === "prompt" ? 2 : 4)),
      ),
    ]
  }
  if (mode === "picture" && picture?.kind === "scene") {
    const hd = head(d, k, w, inner - 50, c, { bare: true })
    return [...sceneNodes(picture.scene, { w: c.w, h: c.h, size: "s", top: tall ? 116 : 102, foot: 0 }), ...onTop(hd)]
  }
  if (mode === "picture" && picture?.kind === "art") {
    const ground = picture.ground ? (tall ? 34 : 22) : 0
    const bust = isBust(picture.art)
    const hd = head(d, k, w, inner - (tall ? 110 : 54), c, { bare: true })
    const rest = inner - hd.h
    const below = {
      w: c.w - 20,
      h: 0,
      right: 12,
      bottom: bust ? 0 : ground ? ground * 0.45 : 10,
      card: c,
    }
    below.h = rest + 12 - below.bottom
    const beside = { ...below, w: c.w - 16 - hd.w - 12, h: c.h - 22, right: 8 }
    const area = (a: typeof below) => {
      const { w: aw, h: ah } = widgetArt[picture.art]
      return Math.min(a.w, (a.h * aw) / ah)
    }
    return [
      ...(ground ? [floor(c, ground, c.h - ground)] : []),
      ...artNodes(picture, area(beside) > area(below) * 1.08 ? beside : below),
      ...onTop(hd),
    ]
  }
  if (mode === "picture" && isMark(picture)) {
    const hd = head(d, k, w, inner - (tall ? 110 : 60), c, { bare: true })
    const size = Math.min(inner - hd.h + 20, c.w * 0.72)
    return [...bigIcon(picture, c.w - size + 6, c.h - size + 8, size), ...onTop(hd)]
  }
  if (mode === "picture" && picture?.kind === "figure") {
    const full = isFull(picture)
    const hd = head(d, k, w, inner - (tall ? 70 : 48), c)
    const rest = inner - hd.h
    if (full) return [...figureIn(picture, 0, 16 + hd.h + 6, c.w, c.h - hd.h - 22, true), ...onTop(hd)]
    return [...(rest > 24 ? figureIn(picture, pad, pad + hd.h + 8, w, rest - 8, false) : []), ...onTop(hd)]
  }
  if (mode === "buttons") {
    const hd = head(d, k, w, inner - c.tap + 2, c)
    const list = d.buttons.map((b) => ({ ...b, label: b.label }))
    return [...onTop(hd), ...slot("buttons", buttonLine(c, k, list, c.h - c.tap - 10, pad, w, true))]
  }
  if (mode === "rows") {
    const rows: Placed[] = d.rows
    const hd = head(d, k, w, inner - 60, c)
    const room = inner - hd.h - 6
    const live = rows.some((r) => r.action)
    if (rows.length === 0)
      return [...onTop(hd), text(d.empty ?? c.labels.empty, "label", k.soft, pad, c.h - pad - 40, w, { lines: 2 })]
    const step = live ? c.tap : 28
    const n = Math.max(1, Math.floor(room / step))
    const nodes = rows.slice(0, n).flatMap((r, i) => {
      const { detail: _detail, progress: _progress, image: _image, tag: _tag, initials: _initials, ...plain } = r
      return move(
        rowNodes({ ...plain, title: r.short ?? r.title }, w, step, 0, k),
        pad,
        c.h - pad - Math.min(rows.length, n) * step + i * step + 3,
      )
    })
    return [...onTop(hd), ...slot("panel", nodes)]
  }
  return onTop(head(d, k, w, inner, c))
}

const panelWidth = (c: FaceContext) => Math.min(170, Math.round(c.w * 0.46))

function medium(d: Face, c: FaceContext): FaceNode[] {
  const mode = modeOf(d, c)
  const k = cardInks
  const tall = c.h > 200
  const has = d.buttons.length > 0
  const inner = c.h - 32
  const left = (w: number, clear = 0): FaceNode[] => {
    const noteLines = !has && d.note ? Math.min(2, countLines(d.note, faceType.small, w)) : 0
    const foot = has ? c.tap - 2 : noteLines ? noteLines * 17 + 6 : clear
    const hd = head(d, k, w, inner - foot, c)
    return [
      ...slot("head", move(hd.nodes, pad, pad)),
      ...(has ? slot("buttons", buttonLine(c, k, d.buttons, c.h - c.tap - 10, pad, w)) : []),
      ...(noteLines && d.note
        ? [text(d.note, "small", k.soft, pad, c.h - pad - noteLines * 17, w, { lines: noteLines })]
        : []),
    ]
  }
  const picture = d.picture
  if (mode === "block" && d.block) {
    const { def, path } = d.block
    const under = def.type === "steps" || (def.type === "heatmap" && (def.grid[0]?.length ?? 0) > 12)
    if (under && !has) {
      const h = def.type === "steps" ? 64 : Math.min(90, inner - 46)
      const hd = head(d, k, c.w - 32, inner - h - 6, c)
      return [
        ...slot("head", move(hd.nodes, pad, pad)),
        ...slot("block", move(blockNodes(def, path, { w: c.w - 32, h, small: true }, k, c), pad, c.h - h - 14)),
      ]
    }
    const pw = panelWidth(c) + (def.type === "prompt" || def.type === "counter" ? 14 : 0)
    const bw = pw - 24
    const max = c.h - 24 - 12
    const compact = def.type === "counter" || def.type === "prompt" || def.type === "split"
    const want = blockHeight(def, bw, c).want
    const listed = def.type === "choice" || def.type === "check" || def.type === "scroll"
    const h =
      def.type === "split"
        ? Math.min(max, want)
        : Math.min(
            max,
            def.type === "counter"
              ? c.tap + 34
              : compact
                ? Math.min(want, c.tap + 20)
                : listed
                  ? Math.max(c.tap, want)
                  : want,
          )
    const y = 12 + (c.h - 24 - h) / 2
    return [
      box(c.w - pw - 12, 12, pw, c.h - 24, 22, "panel", "panel"),
      ...slot(
        "block",
        move(
          blockNodes(def, path, { w: bw, h, small: def.type !== "split", untitled: true }, panelInks, c),
          c.w - pw,
          y,
        ),
      ),
      ...left(c.w - pw - 40),
    ]
  }
  if (mode === "rows") {
    const pw = panelWidth(c)
    const rows: Placed[] = d.rows
    const live = rows.some((r) => r.action)
    const top = d.rowsTitle ? 24 : 0
    const split = d.layout === "split"
    const x = split ? c.w - Math.round(c.w * 0.54) : c.w - pw - 12
    const w = split ? c.w - x - 32 : pw - 26
    const room = (split ? c.h - 24 : c.h - 24 - 8) - top
    const step = live ? c.tap : Math.min(tall ? 46 : 40, Math.max(28, room / Math.max(1, rows.length)))
    const n = Math.max(1, Math.floor((room + 1) / step))
    const pk = split ? cardInks : panelInks
    const lines = rows.map((r, i): Line => ({
      key: String(i),
      h: step,
      draw: (rw) => compactRow(r, rw, step, pk),
    }))
    const body =
      rows.length === 0
        ? [text(d.empty ?? c.labels.empty, "small", pk.soft, 0, room / 2 - 17, w, { lines: 2, align: "center" })]
        : listNodes(
            live ? lines : lines.slice(0, n),
            w,
            Math.min(room, live ? room : n * step),
            "face.rows",
            d.rowsTitle ?? c.title,
            pk,
            c,
          )
    const used = rows.length === 0 ? room : Math.min(room, (live ? rows.length : Math.min(n, rows.length)) * step)
    const y = 12 + (split ? 0 : 4) + top + Math.max(0, (room - used) / 2)
    const title = d.rowsTitle ? [text(d.rowsTitle, "row", pk.ink, x + (split ? 16 : 13), split ? 16 : 20, w)] : []
    const ground = split ? box(0, 0, x, c.h, 0, "panel", "panel") : box(x, 12, pw, c.h - 24, 22, "panel", "panel")
    const lw = x - 30
    if (split) {
      const hd = head(d, panelInks, lw, inner - (has ? c.tap - 2 : 0), c)
      return [
        ground,
        ...title,
        ...slot("rows", move(body, x + 16, y)),
        ...slot("head", move(hd.nodes, pad, pad)),
        ...(has ? slot("buttons", buttonLine(c, panelInks, d.buttons, c.h - c.tap - 10, pad, lw)) : []),
      ]
    }
    return [ground, ...title, ...slot("rows", move(body, x + 13, y)), ...left(lw)]
  }
  if (mode === "picture" && picture?.kind === "scene") {
    const carton = picture.scene === "box"
    const back = sceneNodes(picture.scene, { w: c.w, h: c.h, size: "m", top: 0, foot: 0 })
    if (carton)
      return [
        ...back,
        ...cartonWords(d, c),
        ...(picture.stamp ? stampNodes(picture.stamp, c.w - 18, 20, 130) : cartonPrints(c.w, c.h - 34)),
      ]
    const w = Math.round(c.w * 0.43)
    const hd = head(d, k, w, inner - (has ? c.tap : 0), c)
    return [
      ...back,
      ...slot("head", move(hd.nodes, pad, pad)),
      ...(has ? slot("buttons", buttonLine(c, k, d.buttons, c.h - c.tap - 10, pad, w + 40)) : []),
    ]
  }
  if (mode === "picture" && picture?.kind === "art") {
    const art = widgetArt[picture.art]
    const ratio = art.h / art.w
    const bust = isBust(picture.art)
    const aw = Math.min(ratio < 0.7 ? 168 : 138, (inner + 10) / ratio)
    const ground = picture.ground && !has && !d.note ? (tall ? 40 : 26) : 0
    return [
      ...(ground ? [floor(c, ground, c.h - ground)] : []),
      ...artNodes(picture, {
        w: aw,
        h: inner + (bust ? 14 : ground ? -2 : 4),
        right: 16,
        bottom: bust ? 0 : ground ? ground * 0.45 : tall ? 30 : 14,
        card: c,
      }),
      ...left(c.w - 32 - aw - 12, ground > 16 ? ground - 12 : 0),
    ]
  }
  if (mode === "picture" && isMark(picture)) {
    const size = Math.min(c.h * 0.86, 150)
    return [...bigIcon(picture, c.w - size + 4, (c.h - size) / 2 + 8, size), ...left(c.w - size - 34)]
  }
  if (mode === "picture" && picture?.kind === "figure") {
    if (isFull(picture)) {
      const first = d.buttons[0]
      const bw = first ? Math.min(150, natural(first)) : 0
      const w = c.w - 32 - (bw ? bw + 8 : 0)
      const hd = head(d, k, w, inner - (tall ? 70 : 42), c)
      const y = pad + hd.h + 6
      return [
        ...figureIn(picture, 0, y, c.w, c.h - y, true),
        ...slot("head", move(hd.nodes, pad, pad)),
        ...(first ? slot("buttons", button(c, k, first, c.w - bw - 14, 12, bw)) : []),
      ]
    }
    const first = d.buttons[0]
    const bw = first ? natural(first) : 0
    const wide = c.w - 32 - (bw ? bw + 8 : 0)
    if (flatFigures.has(picture.figure) && d.buttons.length < 2 && !d.note && wide >= 150) {
      const h = Math.min(figureLimit[picture.figure] ?? 60, inner - 50)
      const hd = head(d, k, wide, inner - h - 8, c)
      return [
        ...figureIn(picture, pad, c.h - pad - h, c.w - 32, h, false),
        ...slot("head", move(hd.nodes, pad, pad)),
        ...(first ? slot("buttons", button(c, k, first, c.w - bw - 14, 12, bw)) : []),
      ]
    }
    const fw = picture.figure === "day" || picture.figure === "range" ? 170 : 146
    return [
      ...figureIn(picture, c.w - fw - pad, pad + Math.max(0, (inner - 180) / 2), fw, Math.min(inner, 180), false),
      ...left(c.w - fw - 44),
    ]
  }
  return left(c.w - 32)
}

function compactRow(r: Placed, w: number, h: number, k: FaceInks): FaceNode[] {
  const out: FaceNode[] = []
  const mid = h / 2
  let x = 0
  if (r.done !== undefined) {
    if (r.done) out.push(box(0, mid - 8, 16, 16, 8, k.pill), icon("check", 3, mid - 5, 10, k.on))
    else out.push(draw(0, mid - 8, 16, 16, [{ d: circle(8, 8, 7), stroke: k.soft, width: 2 }]))
    x = 23
  } else if (r.image) {
    out.push({ kind: "image", x: 0, y: mid - 13, w: 26, h: 26, r: 8, src: r.image, alt: "", fx: 50, fy: 50, zoom: 1 })
    x = 34
  } else if (r.icon) {
    out.push(icon(r.icon, 0, mid - 8, 16, r.strong ? k.accent : k.ink))
    x = 24
  }
  const right = r.value ?? r.tag
  const vw = right ? Math.min(widthOf(right, "small") + 2, w * 0.5) : 0
  const room = w - x - vw - (vw ? 6 : 0)
  const title = r.short && widthOf(r.title, "strong") > room ? r.short : r.title
  out.push(text(title, "strong", r.off ? k.soft : k.ink, x, mid - 8.5, room))
  if (right) out.push(text(right, "small", r.strong ? k.say : k.soft, w - vw, mid - 8.5, vw, { align: "end" }))
  if (r.action) out.push(tap(0, 0, w, h, r.title, { kind: "action", action: r.action, path: r.path ?? "face.rows" }))
  return out
}

const onSticker = (n: FaceNode): FaceNode => (n.kind === "text" ? { ...n, ground: "art-sticker" } : n)

/** A parcel: the words live on a shipping label stuck to the box. */
function cartonWords(d: Face, c: FaceContext): FaceNode[] {
  const w = c.size === "m" ? Math.round(c.w * 0.5) : c.w - 60
  const h = c.size === "m" ? c.h - 32 : 112
  const inks: FaceInks = {
    ...cardInks,
    ink: stickerInks.ink,
    soft: stickerInks.soft,
    say: "art-stamp",
    ground: "art-sticker",
  }
  const hd = head(d, inks, w - stickerInks.pad * 2, h - stickerInks.pad * 2, c, { kinds: ["big", "title"] })
  const words = move(hd.nodes, pad + stickerInks.pad, pad + stickerInks.pad).map(onSticker)
  return [...stickerNodes(pad, pad, w, h), ...slot("head", words)]
}

function large(d: Face, c: FaceContext): FaceNode[] {
  const k = cardInks
  const w = c.w - 32
  const picture = d.picture
  const full = isFull(picture) || picture?.kind === "scene"
  const [first] = d.buttons
  const bw = first ? natural(first) : 0
  const main = d.big ?? d.title ?? ""
  const room = w - bw - 12
  const beside =
    first !== undefined &&
    d.buttons.length === 1 &&
    room > 150 &&
    measure(main, faceType.title) <= room * (d.big === undefined ? 2 : 1)
  const line = first !== undefined && !beside ? c.tap + 4 : 0
  const shownPicture = picture !== undefined && d.show !== "rows" && d.show !== "block" && d.show !== "text"
  const want = shownPicture
    ? picture.kind === "scene"
      ? 90
      : picture.kind === "art"
        ? 96
        : isMark(picture)
          ? 104
          : 70
    : 0
  const lower = d.blocks.length > 0 || d.hasRows
  const hd = head(d, k, beside ? room : w, c.h - 26 - line - want - (lower ? 84 : 20), c)
  const top = pad + hd.h + line + 10
  const pk = panelInks
  const pw = full ? c.w - 32 : c.w - 52
  const free = c.h - top - want - 10
  const parts: { h: number; nodes: (h: number) => FaceNode[] }[] = []
  let used = 20
  const needs = d.blocks.map(({ def }) => blockHeight(def, pw, c))
  let least = used
  const fitting = needs.findIndex((need, i) => {
    least += need.min + (i > 0 ? 12 : 0)
    return i > 0 && least > free
  })
  const kept = fitting < 0 ? d.blocks : d.blocks.slice(0, fitting)
  for (const [i, { def, path }] of kept.entries()) {
    const need = needs[i] ?? { min: 0, want: 0 }
    const gap = i > 0 ? 12 : 0
    const others = needs.slice(i + 1, kept.length).reduce((sum, x) => sum + x.min + 12, 0)
    const h = Math.max(Math.min(need.want, free - used - gap - others), Math.min(need.min, c.h - top - 40))
    used += h + gap
    parts.push({ h, nodes: () => blockNodes(def, path, { w: pw, h, small: false }, pk, c) })
  }
  if (d.hasRows && d.show !== "block") {
    const t = d.rowsTitle ? 26 : 0
    const gap = parts.length > 0 ? 12 : 0
    const space = free - used - gap
    const all = d.rows.length === 0 ? 44 : sumRows(d.rows, c)
    const firstRow = d.rows[0] ? rowHeight(d.rows[0], c) : 44
    if (space >= t + firstRow || parts.length === 0) {
      let body = 0
      for (const r of d.rows) {
        const next = rowHeight(r, c)
        if (body > 0 && body + next > space - t) break
        body += next
      }
      const live = d.rows.some((r) => r.action) && all > space - t
      const h = t + (d.rows.length === 0 ? 44 : live ? Math.max(firstRow, space - t) : body)
      used += h + gap
      parts.push({ h, nodes: () => rowsBody(d, pw, h, pk, c) })
    }
  }
  const panel = parts.length > 0 ? used : 0
  const nodes: FaceNode[] = []
  const bottom = panel ? (full ? panel + 4 : panel + 10) : 0
  const mid = c.h - top - bottom
  if (shownPicture && picture) {
    if (picture.kind === "scene") {
      nodes.push(...sceneNodes(picture.scene, { w: c.w, h: c.h, size: "l", top, foot: bottom }))
      if (picture.scene === "box")
        nodes.push(
          ...(picture.stamp
            ? stampNodes(picture.stamp, c.w - 18, Math.min(c.h - bottom - 46, 140), 160)
            : cartonPrints(c.w, Math.min(c.h - bottom - 34, 146))),
        )
    } else if (picture.kind === "art") {
      const ground = !panel && picture.ground ? 40 : 0
      if (ground) nodes.push(floor(c, ground, c.h - ground))
      const art = widgetArt[picture.art]
      const h = mid - (panel ? 0 : 12)
      const aw = Math.min(w * 0.82, (h * art.w) / art.h)
      nodes.push(
        ...artNodes(picture, {
          w: aw,
          h,
          right: (c.w - aw) / 2,
          bottom: panel ? bottom : ground ? ground * 0.45 : isBust(picture.art) ? 0 : 16,
          card: c,
        }),
      )
    } else if (isMark(picture)) {
      const size = mid < 96 || panel > 0 ? 0 : Math.min(mid - 8, 170)
      nodes.push(...bigIcon(picture, c.w - size - 16, top + (mid - size) / 2, size))
    } else if (picture.kind === "figure") {
      if (full) nodes.push(...figureIn(picture, 0, top, c.w, mid + (panel ? 1 : 0), true))
      else {
        const h = mid - (panel ? 12 : 16)
        nodes.push(
          ...slot(
            "picture",
            move(
              figureNodes(picture, { w, h: Math.min(h, figureLimit[picture.figure] ?? 240), full: false }, k),
              pad,
              top + Math.max(0, (h - (figureLimit[picture.figure] ?? 240)) / 2),
            ),
          ),
        )
      }
    }
  }
  if (panel) {
    nodes.push(
      full
        ? box(0, c.h - bottom, c.w, bottom + 2, 0, "panel", "panel")
        : box(10, c.h - bottom, c.w - 20, panel, 22, "panel", "panel"),
    )
    let y = c.h - bottom + 10
    for (const part of parts) {
      nodes.push(...slot("panel", move(part.nodes(part.h), full ? pad : 26, y)))
      y += part.h + 12
    }
  }
  if (picture?.kind === "scene" && picture.scene === "box") nodes.push(...cartonHead(d, c, beside ? room : w))
  else nodes.push(...slot("head", move(hd.nodes, pad, pad)))
  if (line) nodes.push(...slot("buttons", buttonLine(c, k, d.buttons, pad + hd.h + 4, pad, w)))
  if (beside && first) nodes.push(...slot("buttons", button(c, k, first, c.w - bw - 14, 12, bw)))
  if (!panel && !shownPicture && d.note) nodes.push(text(d.note, "small", k.soft, pad, c.h - pad - 34, w, { lines: 2 }))
  return nodes
}

const cartonHead = (d: Face, c: FaceContext, w: number): FaceNode[] => {
  const hd = head(d, cardInks, w, 100, c)
  return slot("head", move(hd.nodes, pad, pad))
}

const behind = (p: FacePhotoDef, x: number, y: number, w: number, h: number) =>
  p.blur
    ? { src: p.blur, alt: "", fx: p.focus?.x ?? 50, fy: p.focus?.y ?? 50, zoom: p.zoom ?? 1, x, y, w, h }
    : undefined

function chip(value: string, x: number, y: number, k: FaceInks, room: number, right = false): FaceNode[] {
  const w = Math.min(room, widthOf(value, "strong") + 20)
  const at = right ? x - w : x
  return [
    box(at, y, w, 28, 14, k === glassInks ? "g-pill" : "pill"),
    text(value, "strong", k === glassInks ? "g-on" : "on", at + 10, y + 5.5, w - 20, {
      align: "center",
      ground: k === glassInks ? "g-pill" : "pill",
    }),
  ]
}

function cover(d: Face, picture: FacePhotoDef | FaceMapDef, c: FaceContext): FaceNode[] {
  const photo = picture.kind === "photo" ? picture : undefined
  const k = photo ? glassInks : panelInks
  const gap = c.size === "s" ? 7 : 10
  const s = c.size === "s"
  const m = c.size === "m"
  const rows: Placed[] = d.rows
  const has = d.buttons.length > 0
  const inside: FaceNode[] = []
  let frame: { x: number; y: number; w: number; h: number }
  if (m) {
    const pw = Math.round(c.w * 0.5)
    const w = pw - 26
    frame = { x: gap, y: gap, w: pw, h: c.h - gap * 2 }
    const note = !has && d.note ? Math.min(2, countLines(d.note, faceType.small, w)) : 0
    const hd = head(d, k, w, frame.h - 24 - (has ? c.tap - 4 : note ? note * 17 + 4 : 0), c)
    inside.push(...slot("head", move(hd.nodes, gap + 13, gap + 12)))
    if (has) inside.push(...slot("buttons", buttonLine(c, k, d.buttons, c.h - gap - c.tap - 6, gap + 13, w)))
    else if (note && d.note)
      inside.push(text(d.note, "small", k.soft, gap + 13, c.h - gap - 12 - note * 17, w, { lines: note }))
  } else {
    const w = c.w - gap * 2 - (s ? 24 : 28)
    const x = gap + (s ? 12 : 14)
    const [first] = d.buttons
    const bw = first && !s ? natural(first) : 0
    const main = d.big ?? d.title ?? ""
    const beside = !s && d.buttons.length === 1 && measure(main, faceType.title) <= w - bw - 10
    const hd = head(d, k, beside ? w - bw - 8 : w, s ? (c.h > 200 ? 110 : 72) : 130, c, { bare: s })
    const block = !s ? d.block : undefined
    const bh = block ? Math.min(blockHeight(block.def, w, c).want, 130) : 0
    const shown = !s && !block ? rows.slice(0, 2) : []
    const rh = shown.length > 0 ? sumRows(shown, c) + 8 : !s && !block && d.hasRows ? 52 : 0
    const two = !s && has && !beside ? c.tap + 4 : 0
    const h = Math.max(beside ? c.tap + 10 : 0, hd.h + two + rh + (bh ? bh + 10 : 0) + (s ? 20 : 26))
    frame = { x: gap, y: c.h - h - gap, w: c.w - gap * 2, h }
    let y = frame.y + (s ? 10 : 13)
    inside.push(...slot("head", move(hd.nodes, x, y)))
    if (beside && first) inside.push(...slot("buttons", button(c, k, first, c.w - gap - bw - 10, frame.y + 6, bw)))
    y = c.h - gap - (s ? 10 : 13) - two - rh - (bh ? bh + 10 : 0)
    if (block)
      inside.push(
        ...slot("block", move(blockNodes(block.def, block.path, { w, h: bh, small: false }, k, c), x, y + 10)),
      )
    else if (shown.length > 0)
      inside.push(
        ...slot(
          "rows",
          move(
            rowLines(shown, k, c).flatMap((l, i) => move(l.draw(w), 0, sumRows(shown.slice(0, i), c))),
            x,
            y + 8,
          ),
        ),
      )
    else if (rh) inside.push(text(d.empty ?? c.labels.empty, "label", k.soft, x, y + 20, w, { align: "center" }))
    if (two) inside.push(...slot("buttons", buttonLine(c, k, d.buttons, c.h - gap - c.tap - 8, x, w)))
  }
  const back: FaceNode[] = []
  if (photo) {
    const f = (photo.focus?.y ?? 50) / 100
    const over = m ? 0 : Math.min(frame.h * 0.9, Math.max(0, (f * c.h - (c.h - frame.h) / 2) / Math.max(0.2, 1 - f)))
    const place = { x: 0, y: -over, w: c.w, h: c.h + over }
    const fx = photo.focus?.x ?? 50
    back.push({
      kind: "image",
      ...place,
      r: 0,
      src: photo.src,
      alt: photo.alt,
      fx,
      fy: photo.focus?.y ?? 50,
      zoom: photo.zoom ?? 1,
    })
    const under = behind(photo, place.x, place.y, place.w, place.h)
    back.push({ kind: "glass", ...frame, r: s ? 22 : 24, slot: "panel", ...(under ? { behind: under } : {}) })
    if (photo.chip)
      back.push(
        ...chip(photo.chip, m ? c.w - gap - 2 : gap + 3, gap + 3, k, c.w - 2 * gap - 6 - (m ? frame.w + 8 : 0), m),
      )
  } else if (picture.kind === "map") {
    const p = m
      ? ([24, 28, 34, frame.w + gap + 24] as const)
      : s
        ? ([22, 24, frame.h + gap + 14, 24] as const)
        : ([40, 40, frame.h + gap + 26, 40] as const)
    const at = m ? ([c.w - 14, c.h - 25] as const) : ([c.w - 14, 10] as const)
    back.push(...mapNodes(picture, c.w, c.h, p, c.labels.mapCredit, at))
    back.push({ ...box(frame.x, frame.y, frame.w, frame.h, s ? 22 : 24, "base", "panel") })
    return [...back, ...inside.map(onBase)]
  }
  return [...back, ...inside]
}

const toBase = <T extends string>(role: T) => (role.startsWith("p-") ? role.slice(2) : role)

function onBase(node: FaceNode): FaceNode {
  switch (node.kind) {
    case "text":
      return {
        ...node,
        color: toBase(node.color) as typeof node.color,
        ...(node.ground ? { ground: toBase(node.ground) as typeof node.ground } : {}),
      }
    case "icon":
      return { ...node, color: toBase(node.color) as typeof node.color }
    case "box":
      return node.fill ? { ...node, fill: toBase(node.fill) as NonNullable<typeof node.fill> } : node
    case "draw":
      return {
        ...node,
        shapes: node.shapes.map((s) => ({
          ...s,
          ...(s.fill ? { fill: toBase(s.fill) as typeof s.fill } : {}),
          ...(s.stroke ? { stroke: toBase(s.stroke) as typeof s.stroke } : {}),
        })),
      }
    case "scroll":
      return { ...node, nodes: node.nodes.map(onBase) }
    default:
      return node
  }
}

function half(d: Face, picture: FaceImagesDef, c: FaceContext): FaceNode[] {
  const k = cardInks
  const list = picture.images
  const frame = (x: number, y: number, w: number, h: number): FaceNode[] => {
    const iw = (w - (list.length - 1) * 3) / list.length
    return slot(
      "picture",
      list.flatMap((p: FaceImageDef, i): FaceNode[] => [
        {
          kind: "image",
          x: x + i * (iw + 3),
          y,
          w: iw,
          h,
          r: 0,
          src: p.src,
          alt: p.alt,
          fx: p.focus?.x ?? 50,
          fy: p.focus?.y ?? 50,
          zoom: 1,
        },
        ...(p.tag && (c.size !== "s" || list.length < 2) ? chip(p.tag, x + i * (iw + 3) + 8, y + 8, k, iw - 16) : []),
      ]),
    )
  }
  const has = d.buttons.length > 0
  if (c.size === "s") {
    const w = c.w - 32
    const hd = head(d, k, w, c.h > 200 ? 84 : 68, c, { bare: true })
    const y = pad + hd.h + 8
    return [...frame(0, y, c.w, c.h - y), ...slot("head", move(hd.nodes, pad, pad))]
  }
  if (c.size === "m") {
    const iw = list.length > 1 ? 176 : Math.round(c.w * 0.41)
    const w = c.w - iw - 30
    const note = !has && d.note ? Math.min(2, countLines(d.note, faceType.small, w)) : 0
    const hd = head(d, k, w, c.h - 32 - (has ? c.tap - 2 : note * 17 + 4), c)
    return [
      ...frame(c.w - iw, 0, iw, c.h),
      ...slot("head", move(hd.nodes, pad, pad)),
      ...(has ? slot("buttons", buttonLine(c, k, d.buttons, c.h - c.tap - 10, pad, w)) : []),
      ...(note && d.note ? [text(d.note, "small", k.soft, pad, c.h - pad - note * 17, w, { lines: note })] : []),
    ]
  }
  const w = c.w - 32
  const hd = head(d, k, w, 110, c)
  const top = pad + hd.h + 10
  const foot = has ? c.tap + 14 : 0
  const free = c.h - top - foot - 110
  const block = d.block
  const bh = block ? Math.min(blockHeight(block.def, w, c).want, free) : 0
  const t = d.rowsTitle ? 26 : 0
  const shown: Placed[] = []
  let used = t
  if (!block)
    for (const r of d.rows) {
      const h = rowHeight(r, c)
      if (used + h > free || shown.length === 3) break
      used += h
      shown.push(r)
    }
  const ph = block ? bh + 14 : d.hasRows ? (shown.length > 0 ? used : 44) + 14 : 0
  const h = c.h - top - ph - foot
  const y = top + h + 8
  return [
    ...frame(0, top, c.w, h),
    ...slot("head", move(hd.nodes, pad, pad)),
    ...(block ? slot("block", move(blockNodes(block.def, block.path, { w, h: bh, small: false }, k, c), pad, y)) : []),
    ...(!block && d.hasRows ? slot("rows", move(rowsBody({ ...d, rows: shown }, w, ph - 14, k, c), pad, y)) : []),
    ...(has ? slot("buttons", buttonLine(c, k, d.buttons, c.h - c.tap - 10, pad, w)) : []),
  ]
}

export interface FaceInput {
  face: WidgetFaceDef
  blocks: readonly { def: WidgetFaceBlock; path: string }[]
}

export function layoutFace({ face, blocks }: FaceInput, c: FaceContext): FaceNode[] {
  const d = pick(face, [...blocks], c)
  if (face.layout === "code" && face.code) return codeCard(face.code, d, c)
  for (const { path } of blocks) {
    const secret = c.values[path]?.secret
    if (!secret || !c.open.has(path)) continue
    if (secret.code) return codeCard(secret.code, d, c, path)
    if (secret.text && measure(secret.text, faceType.row) > (c.size === "l" ? c.w - 100 : secretRoom))
      return wordCard(secret.text, d, c, path)
  }
  const picture = d.picture
  const hidden = d.show !== undefined && d.show !== "picture" && c.size !== "l"
  if (d.layout === "tiles" && d.hasRows) return tiles(d, c)
  if ((picture?.kind === "photo" || picture?.kind === "map") && !hidden) return cover(d, picture, c)
  if (picture?.kind === "images" && !hidden) return half(d, picture, c)
  const { picture: _picture, ...rest } = d
  const card: Face = isInset(picture) || picture?.kind === "scene" ? d : rest
  return c.size === "s" ? small(card, c) : c.size === "m" ? medium(card, c) : large(card, c)
}
