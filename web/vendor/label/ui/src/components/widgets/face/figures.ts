import type { FaceFigureDef, FaceFigureName, FaceTone } from "./schema"
import {
  box,
  circle,
  draw,
  icon,
  move,
  rect,
  round,
  text,
  widthOf,
  type FaceInks,
  type FaceNode,
  type FaceRole,
  type FaceShape,
} from "./nodes"
import { faceType } from "./text"

export interface FigureFrame {
  w: number
  h: number
  /** Edge to edge: the picture touches the sides and the bottom of the card. */
  full: boolean
}

type Draw = (fig: FaceFigureDef, frame: FigureFrame, k: FaceInks) => FaceNode[]

/** Long and low: they need the width of the card. */
export const flatFigures: ReadonlySet<FaceFigureName> = new Set(["coaches", "sound", "day", "week"])
export const fullFigures: ReadonlySet<FaceFigureName> = new Set(["bars", "curve", "stack", "mosaic", "tide"])

export const clamp = (v: number, low: number, high: number) => Math.min(high, Math.max(low, v))
const tones: readonly FaceTone[] = ["accent", "soft", "pill", "mid"]
const tone = (k: FaceInks, name: FaceTone) => k[name]
const part = (value = 0, max = 100) => (max > 0 ? clamp(value / max, 0, 1) : 0)
const count = (value: number | undefined, cap: number) => clamp(Math.round(value ?? 0), 0, cap)

const arc = (cx: number, cy: number, r: number, from: number, to: number) => {
  const end = Math.min(to, from + 0.9999)
  const at = (t: number) => `${round(cx + Math.sin(t * 2 * Math.PI) * r)} ${round(cy - Math.cos(t * 2 * Math.PI) * r)}`
  return `M${at(from)}A${round(r)} ${round(r)} 0 ${end - from > 0.5 ? 1 : 0} 1 ${at(end)}`
}

const spread = (labels: readonly string[], w: number, y: number, color: FaceRole, ground?: FaceRole): FaceNode[] => {
  let shown = labels
  while (shown.length > 2 && shown.reduce((sum, l) => sum + widthOf(l, "small") + 8, 0) > w)
    shown = shown.filter((_, i) => i % 2 === 0)
  const each = w / Math.max(1, shown.length)
  return shown.map((label, i) =>
    text(label, "small", color, i * each, y, each, {
      align: i === 0 ? "start" : i === shown.length - 1 ? "end" : "center",
      ...(ground ? { ground } : {}),
    }),
  )
}

const ring: Draw = (fig, { w, h }, k) => {
  const d = Math.min(w, h, 190)
  const t = Math.max(9, d * 0.1)
  const [x, y, r] = [(w - d) / 2, (h - d) / 2, (d - t) / 2]
  const p = part(fig.value, fig.max)
  const shapes: FaceShape[] = [{ d: arc(d / 2, d / 2, r, 0, 1), stroke: k.mid, width: t }]
  if (p > 0) shapes.push({ d: arc(d / 2, d / 2, r, 0, p), stroke: k.accent, width: t })
  const out: FaceNode[] = [draw(x, y, d, d, shapes, fig.label)]
  const room = d - t * 2 - 10
  if (fig.text && room > 40) {
    const kind = d > 120 && widthOf(fig.text, "title") <= room ? "title" : "row"
    const line = faceType[kind].line
    const caption = fig.caption !== undefined && d > 100
    out.push(
      text(fig.text, kind, k.ink, (w - room) / 2, h / 2 - line / 2 - (caption ? 8 : 0), room, { align: "center" }),
    )
    if (caption)
      out.push(
        text(fig.caption ?? "", "small", k.soft, (w - room) / 2, h / 2 + line / 2 - 8, room, { align: "center" }),
      )
  }
  return out
}

const gauge: Draw = (fig, { w, h }, k) => {
  const labels = fig.labels ?? []
  const foot = labels.length > 0 ? 20 : 0
  const size = Math.min(w, (h - foot) * 1.8, 240)
  const t = Math.max(10, size * 0.09)
  const r = (size - t) / 2
  const height = size / 2 + t / 2
  const [x, y] = [(w - size) / 2, Math.max(0, (h - height - foot) / 2)]
  const p = part(fig.value, fig.max)
  const c = size / 2
  const shapes: FaceShape[] = [{ d: arc(c, c, r, 0.75, 1.25), stroke: k.mid, width: t }]
  if (p > 0) shapes.push({ d: arc(c, c, r, 0.75, 0.75 + p / 2), stroke: k.accent, width: t })
  const out: FaceNode[] = [draw(x, y, size, height, shapes, fig.label)]
  const room = size - t * 2 - 12
  if (fig.text && room > 40 && c - t > 34)
    out.push(
      text(
        fig.text,
        widthOf(fig.text, "title") <= room ? "title" : "row",
        k.ink,
        x + (size - room) / 2,
        y + c - 18,
        room,
        {
          align: "center",
        },
      ),
    )
  if (foot > 0) out.push(...move(spread(labels.slice(0, 2), size, y + height + 3, k.soft), x, 0))
  return out
}

function smooth(points: readonly (readonly [number, number])[]): string {
  let d = ""
  points.forEach(([x, y], i) => {
    const before = points[i - 1]
    if (!before) d = `M${round(x)} ${round(y)}`
    else {
      const m = round((before[0] + x) / 2)
      d += `C${m} ${round(before[1])} ${m} ${round(y)} ${round(x)} ${round(y)}`
    }
  })
  return d
}

const bars: Draw = (fig, { w, h, full }, k) => {
  const values = (fig.values ?? []).map((v) => Math.max(0, v))
  const n = values.length
  const top = Math.max(...values, 0.001)
  const hot = new Set(fig.marks ?? [])
  const labels = fig.labels ?? []
  const own = labels.length === n && labels.every((l) => widthOf(l, "strong") <= w / n - 2)
  const fill = (i: number) => (hot.has(i) ? k.accent : k.mid)
  if (full) {
    const strip = labels.length > 0 && !own ? 30 : 0
    const height = h - strip
    const gap = Math.min(6, (w / n) * 0.24)
    const bw = (w - gap * (n - 1)) / n
    const floor = own ? 34 : Math.max(8, height * 0.1)
    const radius = Math.min(bw / 2, 9)
    const shapes = values.map((v, i): FaceShape => {
      const x = i * (bw + gap)
      const y = height - floor - (v / top) * Math.max(0, height - floor - 2)
      return {
        d: `M${round(x)} ${round(height)}V${round(y + radius)}Q${round(x)} ${round(y)} ${round(x + radius)} ${round(y)}H${round(x + bw - radius)}Q${round(x + bw)} ${round(y)} ${round(x + bw)} ${round(y + radius)}V${round(height)}Z`,
        fill: fill(i),
      }
    })
    if (strip > 0) shapes.push({ d: rect(0, height, w, strip + 2, 0), fill: "panel" })
    const out: FaceNode[] = [draw(0, 0, w, h, shapes, fig.label)]
    if (own) {
      const y = h - 26
      labels.forEach((label, i) => {
        const lw = widthOf(label, "strong") - 1
        const x = clamp(i * (bw + gap) + (bw - lw) / 2, 7, Math.max(7, w - 7 - lw))
        if (hot.has(i)) out.push(box(x - 3, y - 1, lw + 6, 19, 6, "panel"))
        out.push(
          text(label, "strong", hot.has(i) ? "p-ink" : k.ink, x, y, lw, {
            align: "center",
            ground: hot.has(i) ? "panel" : k.mid,
          }),
        )
      })
    } else if (strip > 0) out.push(...move(spread(labels, w - 40, h - 24, "p-soft", "panel"), 20, 0))
    return out
  }
  const foot = labels.length > 0 ? 22 : 0
  const u = w / (n - 0.42)
  const bw = u * 0.58
  const height = h - foot
  return [
    draw(
      0,
      0,
      w,
      height,
      values.map((v, i) => {
        const t = Math.max(height * 0.1, (height * v) / top)
        return { d: rect(i * u, height - t, bw, t, Math.min(bw / 2, 7)), fill: fill(i) }
      }),
      fig.label,
    ),
    ...(foot > 0 ? spread(labels, w, height + 5, k.soft) : []),
  ]
}

const curve: Draw = (fig, { w, h, full }, k) => {
  const raw = fig.values ?? []
  const values = raw.length === 1 ? [raw[0] ?? 0, raw[0] ?? 0] : raw
  const all = fig.target === undefined ? values : [...values, fig.target]
  const [low, high] = [Math.min(...all), Math.max(...all)]
  const [x0, x1] = full ? [-2, w * 0.86] : [5, w - 9]
  const foot = full ? Math.max(16, h * 0.2) : 10
  const y = (v: number) => 10 + (1 - (high > low ? (v - low) / (high - low) : 0.5)) * Math.max(1, h - 10 - foot)
  const points = values.map((v, i): [number, number] => [x0 + (i / (values.length - 1)) * (x1 - x0), y(v)])
  const d = smooth(points)
  const last = points.at(-1) ?? [0, 0]
  const right = full ? w + 2 : last[0]
  const shapes: FaceShape[] = [
    { d: `${d}${full ? `H${round(right)}` : ""}L${round(right)} ${round(h)}L${x0} ${round(h)}Z`, fill: "panel" },
  ]
  if (fig.target !== undefined)
    shapes.push({ d: `M0 ${round(y(fig.target))}H${round(w)}`, stroke: k.soft, width: 2, dash: "1 7" })
  shapes.push({ d, stroke: k.accent, width: 3.5 })
  shapes.push({ d: circle(last[0], last[1], 9), fill: k.ground })
  shapes.push({ d: circle(last[0], last[1], 6), fill: k.accent })
  return [draw(0, 0, w, h, shapes, fig.label)]
}

const tide: Draw = (fig, { w, h }, k) => {
  const y = (t: number) => h * 0.5 - Math.cos(t * 4 * Math.PI) * h * 0.3
  const d = smooth(Array.from({ length: 33 }, (_, i): [number, number] => [(i / 32) * w, y(i / 32)]))
  const p = clamp(part(fig.value, fig.max), 0.04, 0.96)
  return [
    draw(
      0,
      0,
      w,
      h,
      [
        { d: `${d}L${round(w)} ${round(h)}L0 ${round(h)}Z`, fill: k.mid },
        { d, stroke: k.accent, width: 3 },
        { d: rect(p * w - 1.5, y(p), 3, h, 1.5), fill: k.ink },
        { d: circle(p * w, y(p), 8), fill: k.ink },
      ],
      fig.label,
    ),
  ]
}

const dots: Draw = (fig, { w, h }, k) => {
  const n = clamp(Math.round(fig.max ?? 10), 1, 100)
  const on = clamp(fig.value ?? 0, 0, n)
  let best = { columns: n, rows: 1, pitch: 0 }
  for (let columns = 1; columns <= n; columns += 1) {
    const rows = Math.ceil(n / columns)
    const pitch = Math.min(w / (columns - 0.3), h / (rows - 0.3), 54)
    if (pitch > best.pitch) best = { columns, rows, pitch }
  }
  const { columns, rows, pitch } = best
  const size = pitch * 0.7
  const [width, height] = [columns * pitch - pitch * 0.3, rows * pitch - pitch * 0.3]
  const at = (i: number) =>
    circle((i % columns) * pitch + size / 2, Math.floor(i / columns) * pitch + size / 2, size / 2)
  return [
    draw(
      0,
      h - height,
      width,
      height,
      [
        { d: Array.from({ length: n - Math.floor(on) }, (_, i) => at(i + Math.floor(on))).join(""), fill: k.mid },
        { d: Array.from({ length: Math.floor(on) }, (_, i) => at(i)).join(""), fill: k.accent },
      ],
      fig.label,
    ),
  ]
}

const pills: Draw = (fig, { w, h }, k) => {
  const n = clamp(Math.round(fig.max ?? 10), 1, 31)
  const on = count(fig.value, n)
  const t = Math.min(26, (w / n) * 0.66)
  const gap = n > 1 ? Math.min((w - n * t) / (n - 1), t * 0.9) : 0
  const height = Math.min(h, 130)
  return [
    draw(
      0,
      h - height,
      n * t + (n - 1) * gap,
      height,
      Array.from({ length: n }, (_, i) => ({
        d: rect(i * (t + gap), 0, t, height, t / 2),
        fill: i < on ? k.accent : k.mid,
      })),
      fig.label,
    ),
  ]
}

const week: Draw = (fig, { w, h }, k) => {
  const values = Array.from({ length: 7 }, (_, i) => fig.values?.[i] ?? 0)
  const size = Math.min(26, (w - 24) / 7, h)
  const gap = (w - size * 7) / 6
  const labels = fig.labels?.length === 7 && h > size + 22 ? fig.labels : []
  const y = labels.length > 0 ? Math.max(0, h - size - 22) : h - size
  const today = fig.marks?.[0]
  return [
    draw(
      0,
      y,
      w,
      size,
      values.map((v, i) => ({
        d: circle(i * (size + gap) + size / 2, size / 2, size / 2),
        fill: v > 0 ? k.accent : k.mid,
      })),
      fig.label,
    ),
    ...labels.map((label, i) =>
      text(
        label,
        i === today ? "strong" : "small",
        i === today ? k.ink : k.soft,
        i * (size + gap) - gap / 2,
        y + size + 5,
        size + gap,
        {
          align: "center",
        },
      ),
    ),
  ]
}

const month: Draw = (fig, { w, h }, k) => {
  const days = clamp(Math.round(fig.max ?? 30), 28, 31)
  const first = count(fig.target, 6)
  const rows = Math.ceil((first + days) / 7)
  const pitch = Math.min(w / 7, h / rows)
  const step = Math.min(w / 7, pitch * 1.3)
  const size = pitch * 0.9
  const numbers = size >= 19
  const marks = new Set(fig.marks ?? [])
  const today = fig.value
  const width = step * 7
  const at = (day: number) => {
    const i = first + day - 1
    return [(i % 7) * step + step / 2, Math.floor(i / 7) * pitch + pitch / 2] as const
  }
  const list = Array.from({ length: days }, (_, i) => i + 1)
  const dot = numbers ? size / 2 : size * 0.36
  const shapes: FaceShape[] = []
  const shown = list.filter((d) => marks.has(d) || !numbers)
  for (const day of shown) shapes.push({ d: circle(...at(day), dot), fill: marks.has(day) ? k.pill : k.mid })
  if (today !== undefined && list.includes(today))
    shapes.push({ d: circle(...at(today), Math.max(3, dot - 1)), stroke: k.ink, width: 2 })
  const type = { size: Math.min(13, pitch * 0.55), line: 16, weight: 600 as const, track: 0 }
  return [
    draw((w - width) / 2, (h - rows * pitch) / 2, width, rows * pitch, shapes, fig.label),
    ...(numbers
      ? list.map((day) => {
          const [x, y] = at(day)
          const hot = marks.has(day)
          return text(
            String(day),
            "small",
            hot ? k.on : k.ink,
            x - step / 2 + (w - width) / 2,
            y - 8 + (h - rows * pitch) / 2,
            step,
            {
              align: "center",
              type: { ...type, weight: hot || day === today ? 600 : 400 },
              ground: hot ? k.pill : k.ground,
            },
          )
        })
      : []),
  ]
}

const dial = (hours: number) => (hours / 12) * 2 * Math.PI

const clock: Draw = (fig, { w, h }) => {
  const d = Math.min(w, h, 190)
  const c = d / 2
  const point = (a: number, r: number) => [round(c + Math.sin(a) * r), round(c - Math.cos(a) * r)] as const
  const hour = ((fig.value ?? 0) % 24) + 0
  const hand = (a: number, r: number, width: number): FaceShape => ({
    d: `M${c} ${c}L${point(a, r).join(" ")}`,
    stroke: "p-ink",
    width: round(width),
  })
  const shapes: FaceShape[] = [{ d: circle(c, c, c), fill: "panel" }]
  for (const span of fig.spans ?? []) {
    const [a, b] = [dial(span.from), dial(span.to)]
    const long = b - a >= 2 * Math.PI
    shapes.push({
      d: long
        ? circle(c, c, c - 1)
        : `M${c} ${c}L${point(a, c - 1).join(" ")}A${round(c - 1)} ${round(c - 1)} 0 ${b - a > Math.PI ? 1 : 0} 1 ${point(b, c - 1).join(" ")}Z`,
      fill: span.tone === "ink" ? "p-mid" : span.tone ? `p-${span.tone}` : "p-mid",
    })
  }
  for (let i = 0; i < 12; i += 1)
    shapes.push({ d: circle(...point(dial(i), c * 0.84), d * (i % 3 ? 0.012 : 0.024)), fill: "p-ink" })
  shapes.push(hand(dial(hour), c * 0.46, d * 0.045), hand(dial((hour % 1) * 12), c * 0.68, d * 0.032))
  shapes.push({ d: circle(c, c, d * 0.04), fill: "p-ink" })
  return [draw((w - d) / 2, (h - d) / 2, d, d, shapes, fig.label)]
}

const levels = [1, 0.4, 0.6, 0.8, 1]

export function cells(
  grid: readonly (readonly number[])[],
  w: number,
  h: number,
  k: FaceInks,
  label?: string,
): FaceNode[] {
  const rows = grid.length
  const columns = Math.max(1, grid[0]?.length ?? 1)
  const pitch = Math.min(w / (columns - 0.2), h / (rows - 0.2), 40)
  const size = pitch * 0.8
  const bucket = levels.map((opacity, level): FaceShape => ({
    d: grid
      .flatMap((row, y) => row.map((v, x) => (v === level ? rect(x * pitch, y * pitch, size, size, size * 0.3) : "")))
      .join(""),
    fill: level === 0 ? k.mid : k.accent,
    opacity,
  }))
  return [
    draw(
      0,
      0,
      columns * pitch - pitch * 0.2,
      rows * pitch - pitch * 0.2,
      bucket.filter((s) => s.d),
      label,
    ),
  ]
}

const gridFigure: Draw = (fig, { w, h }, k) => cells(fig.grid ?? [[0]], w, h, k, fig.label)

const shares = (fig: FaceFigureDef) => {
  const parts = (fig.parts ?? []).filter((p) => p.value > 0)
  const sum = parts.reduce((total, p) => total + p.value, 0) || 1
  return parts.map(({ label, value, text: words, tone: asked }, i) => ({
    label,
    value,
    text: words,
    share: value / sum,
    tone: asked ?? tones[Math.min(i, 3)] ?? "mid",
  }))
}

const stack: Draw = (fig, { w, h, full }, k) => {
  const parts = shares(fig)
  const height = full ? h : Math.min(h, 26)
  const room = w - (parts.length - 1) * 4
  let x = 0
  return [
    draw(
      0,
      full ? 0 : (h - height) / 2,
      w,
      height,
      parts.map((p) => {
        const width = p.share * room
        const d = rect(x, 0, width, height, full ? 4 : 8)
        x += width + 4
        return { d, fill: tone(k, p.tone) }
      }),
      fig.label,
    ),
  ]
}

type Share = ReturnType<typeof shares>[number]
type Cell = [Share, number, number, number, number]

function divide(list: readonly Share[], x: number, y: number, w: number, h: number): Cell[] {
  const [first, ...rest] = list
  if (!first) return []
  if (rest.length === 0) return [[first, x, y, w, h]]
  const f = clamp(first.share / list.reduce((sum, p) => sum + p.share, 0), 0.12, 0.88)
  return w >= h
    ? [[first, x, y, w * f - 2, h], ...divide(rest, x + w * f + 2, y, w * (1 - f) - 2, h)]
    : [[first, x, y, w, h * f - 2], ...divide(rest, x, y + h * f + 2, w, h * (1 - f) - 2)]
}

const mosaic: Draw = (fig, { w, h, full }, k) => {
  const list = shares(fig)
    .toSorted((a, b) => b.value - a.value)
    .slice(0, 6)
  const out: FaceNode[] = []
  divide(list, 0, 0, w, h).forEach(([p, x, y, cw, ch], i) => {
    const bright = p.tone === "accent" || p.tone === "pill"
    const fill = i === 0 && p.tone === "accent" ? k.pill : bright ? k.pill : k.mid
    const ink = fill === k.pill ? k.on : k.ink
    out.push(box(x, y, cw, ch, full ? 5 : 12, fill))
    const side = full && x < 1 ? 16 : 10
    const room = cw - side - 10 - (full && x + cw > w - 1 ? 6 : 0)
    const value = p.text ?? ""
    const tall = ch > 54 + (full ? 10 : 0)
    if (room > 34 && ch > 34 + (full ? 10 : 0) && value && widthOf(value, "row") <= room)
      out.push(text(value, "row", ink, x + side, y + 9, room, { ground: fill }))
    if (room > 34 && tall && widthOf(p.label, "small") <= room)
      out.push(text(p.label, "small", ink, x + side, y + (value ? 29 : 9), room, { ground: fill }))
  })
  out.push(draw(0, 0, w, h, [], fig.label))
  return out
}

const pie: Draw = (fig, { w, h }, k) => {
  const parts = shares(fig)
  const d = Math.min(w, h, 170)
  const c = d / 2
  let from = 0
  const shapes = parts.map((p): FaceShape => {
    const start = from
    from += p.share
    if (p.share > 0.995) return { d: circle(c, c, c - 1), fill: tone(k, p.tone) }
    const gap = Math.min(0.004, p.share / 4)
    return { d: `M${c} ${c}L${arc(c, c, c - 1, start + gap, from - gap).slice(1)}Z`, fill: tone(k, p.tone) }
  })
  return [draw((w - d) / 2, (h - d) / 2, d, d, shapes, fig.label)]
}

const sun: Draw = (fig, { w, h }, k) => {
  const foot = (fig.labels?.length ?? 0) > 0 ? 20 : 0
  const height = Math.min(h - foot, w * 0.62)
  const base = height - 14
  const r = Math.max(8, Math.min(w / 2 - 14, base - 12))
  const c = w / 2
  const p = part(fig.value, fig.max)
  const a = Math.PI * (1 - p)
  const [x, y] = [c + Math.cos(a) * r, base - Math.sin(a) * r]
  const top = (h - foot - height) / 2
  const shapes: FaceShape[] = [
    {
      d: `M${round(c - r)} ${round(base)}A${round(r)} ${round(r)} 0 0 1 ${round(c + r)} ${round(base)}`,
      stroke: k.mid,
      width: 4,
      dash: "1 9",
    },
  ]
  if (p > 0)
    shapes.push({
      d: `M${round(c - r)} ${round(base)}A${round(r)} ${round(r)} 0 0 1 ${round(x)} ${round(y)}`,
      stroke: k.accent,
      width: 4,
    })
  shapes.push(
    { d: rect(0, base + 3, w, 4, 2), fill: k.mid },
    { d: circle(x, y, Math.max(9, r * 0.17)), fill: k.accent },
  )
  return [
    draw(0, top, w, height, shapes, fig.label),
    ...(foot > 0 ? spread((fig.labels ?? []).slice(0, 2), w, top + height + 3, k.soft) : []),
  ]
}

const moon: Draw = (fig, { w, h }, k) => {
  const d = Math.min(w, h, 170)
  const r = round(d / 2)
  const phase = part(fig.value, fig.max ?? 1)
  const f = Math.cos(phase * 2 * Math.PI)
  const waxing = phase < 0.5
  return [
    draw(
      (w - d) / 2,
      (h - d) / 2,
      d,
      d,
      [
        { d: circle(r, r, r), fill: k.mid },
        {
          d: `M${r} 0A${r} ${r} 0 0 ${waxing ? 1 : 0} ${r} ${round(d)}A${round(Math.abs(f) * r)} ${r} 0 0 ${f > 0 === waxing ? 0 : 1} ${r} 0Z`,
          fill: k.accent,
        },
      ],
      fig.label,
    ),
  ]
}

const flight: Draw = (fig, { w, h }, k) => {
  const labels = fig.labels?.slice(0, 2) ?? []
  const foot = labels.length > 0 ? 22 : 0
  const height = Math.min(h - foot, w * 0.42)
  const top = Math.max(0, (h - height - foot) / 2)
  const at = (t: number): [number, number] => [
    10 + (w - 20) * t,
    height - 6 - 4 * t * (1 - t) * Math.max(0, height - 26),
  ]
  const way = (to: number) =>
    Array.from({ length: 25 }, (_, i) => at((to * i) / 24))
      .map(([x, y], i) => `${i ? "L" : "M"}${round(x)} ${round(y)}`)
      .join("")
  const p = part(fig.value, fig.max)
  const [x, y] = at(p)
  const [nx, ny] = at(Math.min(1, p + 0.02))
  const shapes: FaceShape[] = [{ d: way(1), stroke: k.mid, width: 4 }]
  if (p > 0) shapes.push({ d: way(p), stroke: k.accent, width: 4 })
  shapes.push({ d: circle(10, height - 6, 6) + circle(w - 10, height - 6, 6), fill: k.ink })
  const out: FaceNode[] = [draw(0, top, w, height, shapes, fig.label)]
  if (p > 0.04 && p < 0.97)
    out.push(
      icon("airplane-tilt", x - 13, top + y - 13, 26, k.ink, {
        turn: round((Math.atan2(ny - y, nx - x) * 180) / Math.PI + 45),
      }),
    )
  labels.forEach((label, i) =>
    out.push(text(label, "strong", k.ink, i * (w / 2), top + height + 4, w / 2, { align: i === 0 ? "start" : "end" })),
  )
  return out
}

const span: Draw = (fig, { w, h }, k) => {
  const labels = fig.labels ?? []
  const spans = fig.spans ?? []
  const from = Math.min(8, ...spans.map((s) => s.from))
  const to = Math.max(22, ...spans.map((s) => s.to))
  const x = (t: number) => ((clamp(t, from, to) - from) / (to - from)) * w
  const height = clamp(h - 8 - (labels.length > 0 ? 22 : 0), 12, 34)
  const r = Math.min(height / 2, 10)
  const top = Math.max(0, (h - height - 8 - (labels.length > 0 ? 20 : 0)) / 2)
  const shapes: FaceShape[] = [{ d: rect(0, 4, w, height, r), fill: k.mid }]
  for (const s of spans)
    shapes.push({
      d: rect(x(s.from), 4, Math.max(4, x(s.to) - x(s.from)), height, r),
      fill: tone(k, s.tone ?? "accent"),
    })
  if (fig.value !== undefined)
    shapes.push({ d: rect(clamp(x(fig.value) - 1.5, 0, w - 3), 0, 3, height + 8, 1.5), fill: k.ink })
  return [
    draw(0, top, w, height + 8, shapes, fig.label),
    ...(labels.length > 0 && h >= height + 28 ? spread(labels, w, top + height + 11, k.soft) : []),
  ]
}

const range: Draw = (fig, { w, h }, k) => {
  const list = (fig.ranges ?? []).slice(0, Math.max(1, Math.floor(h / 21)))
  const low = Math.min(...list.map((r) => Math.min(r.low, r.high)))
  const high = Math.max(...list.map((r) => Math.max(r.low, r.high)), low + 1)
  const name = Math.min(w * 0.3, Math.max(...list.map((r) => widthOf(r.label, "small"))) + 8)
  const num = Math.min(
    w * 0.22,
    Math.max(...list.flatMap((r) => [widthOf(String(r.low), "small"), widthOf(String(r.high), "strong")])) + 4,
  )
  const track = w - name - num * 2 - 8
  const pitch = Math.min(29, h / list.length)
  const top = (h - pitch * list.length) / 2
  const out: FaceNode[] = []
  const shapes: FaceShape[] = []
  list.forEach((r, i) => {
    const y = top + i * pitch + (pitch - 17) / 2
    const [a, b] = [Math.min(r.low, r.high), Math.max(r.low, r.high)]
    const x = (v: number) => ((v - low) / (high - low)) * track
    shapes.push({ d: rect(0, y + 4.5, track, 8, 4), fill: k.mid })
    shapes.push({ d: rect(Math.min(x(a), track - 8), y + 4.5, Math.max(8, x(b) - x(a)), 8, 4), fill: k.accent })
    out.push(text(r.label, "small", k.soft, 0, y, name - 4))
    out.push(text(String(r.low), "small", k.soft, name, y, num, { align: "center", tabular: true }))
    out.push(text(String(r.high), "strong", k.ink, w - num, y, num, { align: "end", tabular: true }))
  })
  return [draw(name + num + 4, 0, track, h, shapes, fig.label), ...out]
}

const seats: Draw = (fig, { w, h }, k) => {
  const rows = 6
  const width = Math.min(w, h * 1.9)
  const height = width / 1.9
  const c = width / 2
  const r0 = width * 0.17
  const step = (width / 2 - r0 - 5) / (rows - 1)
  const size = Math.min(step * 0.33, 8)
  const total = rows * 9 + 45
  const me = Math.floor(part(fig.value, fig.max) * (total - 1))
  const other: string[] = [rect(c - width * 0.1, 0, width * 0.2, Math.max(6, height * 0.07), 4)]
  let mine = ""
  let seat = 0
  for (let i = 0; i < rows; i += 1) {
    const n = 9 + i * 3
    for (let j = 0; j < n; j += 1) {
      const a = Math.PI * (0.06 + (0.88 * j) / (n - 1))
      const r = r0 + i * step
      const [x, y] = [c - Math.cos(a) * r, Math.sin(a) * r * 0.92 + height * 0.06]
      if (seat === me) mine = circle(x, y, size * 1.45)
      else other.push(circle(x, y, size))
      seat += 1
    }
  }
  return [
    draw(
      (w - width) / 2,
      (h - height) / 2,
      width,
      height,
      [
        { d: other.join(""), fill: k.mid },
        { d: mine, fill: k.accent },
      ],
      fig.label,
    ),
  ]
}

const doors: Draw = (fig, { w, h }, k) => {
  const n = clamp(Math.round(fig.max ?? 20), 2, 60)
  const height = Math.min(h, 150)
  let columns = Math.max(1, Math.round(Math.sqrt((n * w) / (height * 1.2))))
  columns = Math.min(columns, n)
  const rows = Math.ceil(n / columns)
  const [cw, ch] = [(w - (columns - 1) * 5) / columns, (height - (rows - 1) * 5) / rows]
  const me = count(fig.value, n) - 1
  const cell = (i: number) => [(i % columns) * (cw + 5), Math.floor(i / columns) * (ch + 5)] as const
  const all = Array.from({ length: n }, (_, i) => i)
  const knob = (i: number) => circle(cell(i)[0] + cw - 8, cell(i)[1] + ch / 2, 2.4)
  return [
    draw(
      0,
      h - height,
      w,
      height,
      [
        {
          d: all
            .filter((i) => i !== me)
            .map((i) => rect(...cell(i), cw, ch, 6))
            .join(""),
          fill: k.mid,
        },
        { d: me >= 0 ? rect(...cell(me), cw, ch, 6) : "", fill: k.accent },
        { d: cw > 18 ? all.map(knob).join("") : "", fill: "panel" },
      ],
      fig.label,
    ),
  ]
}

const coaches: Draw = (fig, { w, h }, k) => {
  const n = clamp(Math.round(fig.max ?? 8), 2, 16)
  const height = Math.min(h, 34)
  const cw = (w - (n - 1) * 4) / n
  const me = count(fig.value, n) - 1
  return [
    draw(
      0,
      (h - height) / 2,
      w,
      height,
      Array.from({ length: n }, (_, i): FaceShape => {
        const x = i * (cw + 4)
        const nose = `M${round(x)} 5q0 -5 5 -5h${round(cw * 0.35)}q${round(cw * 0.4)} 0 ${round(cw * 0.65 - 5)} ${round(height - 5)}q0 5 -5 5h${round(-(cw - 10))}q-5 0 -5 -5z`
        return { d: i === n - 1 ? nose : rect(x, 0, cw, height, 5), fill: i === me ? k.accent : k.mid }
      }),
      fig.label,
    ),
  ]
}

const sound: Draw = (fig, { w, h }, k) => {
  const n = Math.max(6, Math.min(34, Math.floor(w / 6)))
  const u = w / n
  const height = Math.min(h, 56)
  const p = part(fig.value, fig.max)
  const at = (i: number) => {
    const t = height * (0.25 + 0.75 * Math.abs(Math.sin(i * 1.7) * Math.cos(i * 0.63)))
    return rect(i * u, (height - t) / 2, u * 0.56, t, u * 0.28)
  }
  const list = Array.from({ length: n }, (_, i) => i)
  return [
    draw(
      0,
      (h - height) / 2,
      w,
      height,
      [
        {
          d: list
            .filter((i) => i / n >= p)
            .map(at)
            .join(""),
          fill: k.mid,
        },
        {
          d: list
            .filter((i) => i / n < p)
            .map(at)
            .join(""),
          fill: k.accent,
        },
      ],
      fig.label,
    ),
  ]
}

const figures: Record<FaceFigureName, Draw> = {
  ring,
  gauge,
  bars,
  curve,
  dots,
  pills,
  week,
  month,
  clock,
  grid: gridFigure,
  stack,
  mosaic,
  pie,
  sun,
  moon,
  flight,
  tide,
  day: span,
  range,
  seats,
  doors,
  coaches,
  sound,
}

export const figureNodes = (fig: FaceFigureDef, frame: FigureFrame, k: FaceInks): FaceNode[] =>
  frame.w < 8 || frame.h < 8 ? [] : figures[fig.figure](fig, frame, k)

export const figureLimit: Partial<Record<FaceFigureName, number>> = {
  coaches: 46,
  sound: 60,
  week: 60,
  day: 70,
  pills: 130,
  doors: 150,
}
