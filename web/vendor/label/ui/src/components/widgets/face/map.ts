import { icon, box, circle, draw, round, text, type FaceNode, type FaceShape } from "./nodes"
import type { FaceMapDef } from "./schema"

type Pad = readonly [number, number, number, number]
type Point = readonly [number, number]

const radians = Math.PI / 180
const meters = 111_320

const pairs = (line: readonly number[], scale: number): Point[] => {
  const out: Point[] = []
  for (let i = 0; i + 1 < line.length; i += 2) out.push([(line[i + 1] ?? 0) * meters * scale, -(line[i] ?? 0) * meters])
  return out
}

function bounds(lines: readonly Point[][]) {
  let [x0, x1, y0, y1] = [Infinity, -Infinity, Infinity, -Infinity]
  for (const line of lines)
    for (const [x, y] of line) {
      x0 = Math.min(x0, x)
      x1 = Math.max(x1, x)
      y0 = Math.min(y0, y)
      y1 = Math.max(y1, y)
    }
  return { x0, x1, y0, y1 }
}

function along(line: readonly Point[], t: number): { at: Point; index: number } {
  const lengths = line.slice(1).map(([x, y], i) => Math.hypot(x - (line[i]?.[0] ?? x), y - (line[i]?.[1] ?? y)))
  let left = lengths.reduce((a, b) => a + b, 0) * t
  for (let i = 0; i < lengths.length; i += 1) {
    const length = lengths[i] ?? 0
    if (left <= length || i === lengths.length - 1) {
      const f = length > 0 ? Math.min(1, left / length) : 0
      const [a, b] = [line[i] ?? [0, 0], line[i + 1] ?? [0, 0]]
      return {
        at: [(a[0] ?? 0) + ((b[0] ?? 0) - (a[0] ?? 0)) * f, (a[1] ?? 0) + ((b[1] ?? 0) - (a[1] ?? 0)) * f],
        index: i,
      }
    }
    left -= length
  }
  return { at: line[0] ?? [0, 0], index: 0 }
}

const creditWidth = 96

const widths = [1.6, 2.6, 4.4, 6.4]
const opacities = [0.45, 0.62, 0.85, 1]

export function mapNodes(map: FaceMapDef, w: number, h: number, pad: Pad, credit: string, at: Point): FaceNode[] {
  const anchor = map.route?.[0] ?? map.streets[0]?.line[0] ?? 0
  const scale = Math.cos(anchor * radians)
  const streets = map.streets.map((s) => ({ width: s.width ?? 1, points: pairs(s.line, scale) }))
  const route = map.route ? pairs(map.route, scale) : undefined
  const b = bounds(route ? [route] : streets.map((s) => s.points))
  const [top, right, bottom, left] = pad
  const [iw, ih] = [Math.max(20, w - left - right), Math.max(20, h - top - bottom)]
  const s = Math.min(iw / Math.max(60, b.x1 - b.x0), ih / Math.max(60, b.y1 - b.y0), 0.9)
  const [cx, cy] = [(b.x0 + b.x1) / 2, (b.y0 + b.y1) / 2]
  const X = (x: number) => left + iw / 2 + (x - cx) * s
  const Y = (y: number) => top + ih / 2 + (y - cy) * s
  const path = (points: readonly Point[]) =>
    points.map(([x, y], i) => `${i ? "L" : "M"}${Math.round(X(x) * 10) / 10} ${Math.round(Y(y) * 10) / 10}`).join("")
  const seen = (points: Point[]) => {
    const p = bounds([points])
    return X(p.x1) > -10 && X(p.x0) < w + 10 && Y(p.y1) > -10 && Y(p.y0) < h + 10
  }
  const zoom = Math.max(0.7, Math.min(1.9, s / 0.28))
  const shapes: FaceShape[] = [{ d: `M0 0H${round(w)}V${round(h)}H0Z`, fill: "panel" }]
  const parks = (map.parks ?? []).map((p) => pairs(p, scale)).filter(seen)
  if (parks.length > 0) shapes.push({ d: parks.map((p) => `${path(p)}Z`).join(""), fill: "base", opacity: 0.75 })
  widths.forEach((width, level) => {
    const d = streets
      .filter((x) => x.width === level && seen(x.points))
      .map((x) => path(x.points))
      .join("")
    if (d) shapes.push({ d, stroke: "p-mid", width: round(width * zoom), opacity: opacities[level] ?? 1 })
  })
  const marks: FaceNode[] = []
  const mark = ([x, y]: Point, name: NonNullable<FaceMapDef["here"]>, size: number, hot: boolean) => {
    const px = Math.min(w - size / 2 - 4, Math.max(size / 2 + 4, X(x)))
    const py = Math.min(h - bottom + 8, Math.max(size / 2 + 4, Y(y)))
    marks.push(box(px - size / 2 - 2.5, py - size / 2 - 2.5, size + 5, size + 5, size, "panel"))
    marks.push(box(px - size / 2, py - size / 2, size, size, size / 2, hot ? "p-pill" : "p-ink"))
    marks.push(icon(name, px - size / 4, py - size / 4, size / 2, hot ? "p-on" : "panel"))
  }
  if (route && route.length > 1) {
    const line = round(6 * Math.min(1.25, zoom))
    const now = along(route, map.done ?? 0)
    shapes.push({ d: path(route), stroke: "panel", width: line + 5 })
    if (map.done)
      shapes.push({ d: path([...route.slice(0, now.index + 1), now.at]), stroke: "p-soft", width: line, opacity: 0.55 })
    if ((map.done ?? 0) < 1)
      shapes.push({ d: path([now.at, ...route.slice(now.index + 1)]), stroke: "p-accent", width: line })
    const start = route[0]
    if (start && !map.done)
      shapes.push(
        { d: circle(X(start[0]), Y(start[1]), 7), fill: "p-ink" },
        { d: circle(X(start[0]), Y(start[1]), 3), fill: "panel" },
      )
    const end = route.at(-1)
    if (end) mark(end, map.end ?? "house", 32, false)
    if (map.here) mark(now.at, map.here, 36, true)
  }
  return [
    draw(0, 0, w, h, shapes, map.label),
    ...marks,
    box(at[0] - creditWidth, at[1], creditWidth, 15, 7, "panel", "credit"),
    text(credit, "credit", "p-soft", at[0] - creditWidth + 4, at[1] + 2, creditWidth - 8, {
      align: "center",
      ground: "panel",
      slot: "credit",
    }),
  ]
}
