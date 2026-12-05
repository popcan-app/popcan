import { ICONS } from "./catalog"
import type { IconFinish, IconGround, IconId, LidId, TabFinish } from "./catalog"
import { mix, rgba, rgbOf } from "./color"
import { context2d, createSurface } from "./surface"

export interface FlatIconOptions {
  color: string
  icon: IconId
  text: string
  lidText: string
  tab: TabFinish
  lid: LidId
  ground: IconGround
  finish: IconFinish
  dpr: number
}

interface FlatLid {
  a: string
  b: string
  c: string
  d: string
}

type Stop = readonly [number, string]
type Box = readonly [number, number, number, number]
type Layer = [HTMLCanvasElement, CanvasRenderingContext2D]

const FLAT_LIDS: Record<LidId, FlatLid> = {
  silver: { a: "#f5f7f9", b: "#c6cbd1", c: "#8f969d", d: "#535a61" },
  gold: { a: "#fcf1d4", b: "#dcb96b", c: "#a6823a", d: "#5f461a" },
  black: { a: "#7a7e85", b: "#43464c", c: "#2a2c31", d: "#0e0f11" },
}

const FLAT_ICON_BOX: Record<IconId, Box> = {
  spark: [2, 2, 22, 22],
  bolt: [4.5, 2, 18.5, 22],
  heart: [1.91, 4.5, 20.09, 21],
  star: [2.5, 2.5, 21.5, 20.5],
  drop: [5, 2.2, 19, 21.8],
  leaf: [4, 3.5, 20.5, 21],
  cloud: [2.5, 5.21, 23.65, 19.5],
  phone: [5.5, 2, 18.5, 22],
  play: [8.5, 4.5, 20, 19.5],
}

const FLAT = {
  OUT: "M 42 260 A 238.0 255 0 0 1 518 260 L 518 570 A 238.0 255 0 0 1 42 570 Z",
  RIM: "M 66 260 A 214.0 231 0 0 1 494 260 L 494 570 A 214.0 231 0 0 1 66 570 Z",
  DOME: "M 84 260 A 196 213 0 0 1 476 260 L 476 330 Q 476 362 444 362 L 116 362 Q 84 362 84 330 Z",
  SLOT: "M 135 612 L 135 555 A 145 145 0 0 1 425 555 L 425 612 A 29.5 29.5 0 0 1 366 612 L 366 555 A 86 86 0 0 0 194 555 L 194 612 A 29.5 29.5 0 0 1 135 612 Z",
  TEAR: "M 25.81 38.50 L 35.45 71.72 A 15.15 15.15 0 0 0 64.55 71.72 L 74.19 38.50 A 24.90 20.84 0 1 0 25.81 38.50 Z",
  OPEN: "M 35.39 30.88 C 35.39 35.39 36.29 38.09 39.45 38.54 C 41.70 38.82 43.51 37.64 44.86 37.01 L 55.14 37.01 C 56.49 37.64 58.30 38.82 60.55 38.54 C 63.71 38.09 64.61 35.39 64.61 30.88 C 64.61 24.88 58.61 18.56 50 18.56 C 41.39 18.56 35.39 24.88 35.39 30.88 Z",
  HOOKS:
    "M 35.39 30.88 C 35.39 35.39 36.29 38.09 39.45 38.54 C 41.70 38.82 43.51 37.64 44.86 37.01 M 64.61 30.88 C 64.61 35.39 63.71 38.09 60.55 38.54 C 58.30 38.82 56.49 37.64 55.14 37.01",
  ARCH: "M 28.38 34.49 A 21.65 17.23 0 1 1 71.62 34.49",
} as const

const FLAT_DEFAULTS: FlatIconOptions = {
  color: "#E8442E",
  icon: "spark",
  text: "POPCAN",
  lidText: "PLEASE RECYCLE",
  tab: "color",
  lid: "silver",
  ground: "light",
  finish: "gloss",
  dpr: 1,
}

type LooseOptions = { [K in keyof FlatIconOptions]: FlatIconOptions[K] | undefined }

interface StrokeExtra {
  translate?: readonly [number, number]
  cap?: CanvasLineCap
  join?: CanvasLineJoin
}

interface ArcPoint {
  x: number
  y: number
  r: number
  c: string
}

function normalizeHex(value: string | undefined): string {
  let hex = (value ?? "").replace("#", "").trim()
  if (hex.length === 3)
    hex = hex
      .split("")
      .map((ch) => ch + ch)
      .join("")
  if (!/^[0-9a-fA-F]{6}$/.test(hex)) hex = "E8442E"
  return mix(`#${hex}`, "#000000", 0)
}

function lidOf(id: unknown): FlatLid {
  return typeof id === "string" && Object.hasOwn(FLAT_LIDS, id) ? FLAT_LIDS[id as LidId] : FLAT_LIDS.silver
}

function iconOf(id: unknown): IconId {
  return typeof id === "string" && Object.hasOwn(ICONS, id) ? (id as IconId) : "spark"
}

const circle = (x: CanvasRenderingContext2D, cx: number, cy: number, r: number) => {
  x.beginPath()
  x.arc(cx, cy, r, 0, Math.PI * 2)
}
const radial = (x: CanvasRenderingContext2D, cx: number, cy: number, r: number, stops: readonly Stop[]) => {
  const grad = x.createRadialGradient(cx, cy, 0, cx, cy, r)
  for (const [o, col] of stops) grad.addColorStop(Math.min(1, Math.max(0, o)), col)
  return grad
}
const conic = (x: CanvasRenderingContext2D, fromDeg: number, cx: number, cy: number, stops: readonly Stop[]) => {
  const grad = x.createConicGradient(((fromDeg - 90) * Math.PI) / 180, cx, cy)
  for (const [o, col] of stops) grad.addColorStop(Math.min(1, Math.max(0, o)), col)
  return grad
}
const repeatingConic = (
  x: CanvasRenderingContext2D,
  fromDeg: number,
  cx: number,
  cy: number,
  stops: readonly Stop[],
) => {
  const period = stops.at(-1)?.[0] ?? 360
  const grad = x.createConicGradient(((fromDeg - 90) * Math.PI) / 180, cx, cy)
  for (let turn = 0; turn < 360; turn += period)
    for (const [d, col] of stops) {
      const o = (turn + d) / 360
      if (o <= 1) grad.addColorStop(o, col)
    }
  return grad
}

const arc = (chars: readonly string[], r: number, a0: number, step: number, flip: boolean): ArcPoint[] =>
  chars.map((ch, i) => {
    const deg = a0 + i * step
    const t = (deg * Math.PI) / 180
    return { x: 50 + r * Math.sin(t), y: 50 - r * Math.cos(t), r: flip ? deg - 180 : deg, c: ch }
  })
const metrics = (x: CanvasRenderingContext2D, font: string): [number, number] => {
  x.font = font
  const m = x.measureText("H")
  const asc = m.fontBoundingBoxAscent
  const desc = m.fontBoundingBoxDescent
  return Number.isFinite(asc) && Number.isFinite(desc)
    ? [asc, desc]
    : [x.measureText("M").width * 1.1, x.measureText("M").width * 0.3]
}

const P2 = (d: string) => new Path2D(d)
const stroke = (
  x: CanvasRenderingContext2D,
  path: Path2D,
  color: string,
  alpha: number,
  width: number,
  extra?: StrokeExtra,
) => {
  x.save()
  if (extra?.translate) x.translate(extra.translate[0], extra.translate[1])
  x.strokeStyle = rgba(color, alpha)
  x.lineWidth = width
  x.lineCap = extra?.cap ?? "butt"
  x.lineJoin = extra?.join ?? "miter"
  x.stroke(path)
  x.restore()
}
const fill = (x: CanvasRenderingContext2D, path: Path2D, color: string, alpha: number) => {
  x.fillStyle = rgba(color, alpha)
  x.fill(path)
}

const tabT = (x: CanvasRenderingContext2D) => {
  x.translate(50, 50)
  x.rotate(Math.PI)
  x.scale(0.054, 0.054)
  x.translate(-280, -555)
}

const iconT = (x: CanvasRenderingContext2D) => {
  x.translate(43.75, 62.49)
  x.scale(0.521, 0.521)
}

export function drawFlatIcon(canvas: HTMLCanvasElement, size: number, opts: Partial<FlatIconOptions>): void {
  const p: LooseOptions = { ...FLAT_DEFAULTS, ...opts }
  const S = Math.max(16, Math.min(1024, size || 440))
  const dpr = p.dpr || 1
  const N = Math.round(S * dpr)
  canvas.width = N
  canvas.height = N
  const k = N / 100
  const make = (): Layer => {
    const surface = createSurface(N, N)
    const layer = context2d(surface)
    layer.setTransform(k, 0, 0, k, 0, 0)
    return [surface, layer]
  }
  const ctx = context2d(canvas)
  ctx.setTransform(k, 0, 0, k, 0, 0)
  ctx.clearRect(0, 0, 100, 100)

  const c = normalizeHex(p.color)
  const [r0, g0, b0] = rgbOf(c)
  const luma = (0.2126 * r0 + 0.7152 * g0 + 0.0722 * b0) / 255
  const cLight = mix(c, "#ffffff", 0.22)
  const cDark = mix(c, "#000000", 0.42)
  const L = lidOf(p.lid)
  const T: FlatLid =
    p.tab === "metal"
      ? L
      : { a: mix(c, "#ffffff", 0.5), b: mix(c, "#ffffff", 0.08), c: mix(c, "#000000", 0.3), d: mix(c, "#000000", 0.6) }
  const icon = iconOf(p.icon)
  const printColor = luma > 0.6 ? "#18181c" : "#ffffff"

  const deviceShadow = (x: CanvasRenderingContext2D, ox: number, oy: number, blurUser: number, color: string) => {
    x.shadowOffsetX = ox * k
    x.shadowOffsetY = oy * k
    x.shadowBlur = blurUser * k
    x.shadowColor = color
  }
  const shadowOnly = (
    target: CanvasRenderingContext2D,
    source: HTMLCanvasElement,
    dxDev: number,
    dyDev: number,
    sigmaDev: number,
    color: string,
  ) => {
    const FAR = N * 4
    target.save()
    target.setTransform(1, 0, 0, 1, 0, 0)
    target.shadowOffsetX = FAR + dxDev
    target.shadowOffsetY = dyDev
    target.shadowBlur = sigmaDev * 2
    target.shadowColor = color
    target.drawImage(source, -FAR, 0)
    target.restore()
  }
  const insetShadow = (cx: number, cy: number, r: number, ox: number, oy: number, blur: number, color: string) => {
    const [mc, mx] = make()
    mx.beginPath()
    mx.rect(-50, -50, 200, 200)
    mx.arc(cx, cy, r, 0, Math.PI * 2, true)
    mx.fillStyle = "#000"
    mx.fill("evenodd")
    ctx.save()
    circle(ctx, cx, cy, r)
    ctx.clip()
    shadowOnly(ctx, mc, ox * k, oy * k, (blur / 2) * k, color)
    ctx.restore()
  }
  const hasRoundRect = typeof ctx.roundRect === "function"

  const R = 22.5
  ctx.save()
  ctx.beginPath()
  if (hasRoundRect) ctx.roundRect(0, 0, 100, 100, R)
  else {
    ctx.moveTo(R, 0)
    ctx.arcTo(100, 0, 100, 100, R)
    ctx.arcTo(100, 100, 0, 100, R)
    ctx.arcTo(0, 100, 0, 0, R)
    ctx.arcTo(0, 0, 100, 0, R)
    ctx.closePath()
  }
  ctx.clip()
  if (p.ground === "color") {
    ctx.fillStyle = radial(ctx, 30, 18, Math.hypot(70, 82), [
      [0, cLight],
      [1, cDark],
    ])
  } else {
    const angle = (160 * Math.PI) / 180
    const dx = Math.sin(angle)
    const dy = -Math.cos(angle)
    const len = Math.abs(100 * dx) + Math.abs(100 * dy)
    const grad = ctx.createLinearGradient(
      50 - (dx * len) / 2,
      50 - (dy * len) / 2,
      50 + (dx * len) / 2,
      50 + (dy * len) / 2,
    )
    const [s0, s1] = p.ground === "dark" ? ["#2b2c31", "#111215"] : ["#fbfaf7", "#e6e2db"]
    grad.addColorStop(0, s0)
    grad.addColorStop(1, s1)
    ctx.fillStyle = grad
  }
  ctx.fillRect(0, 0, 100, 100)

  ctx.save()
  ctx.fillStyle = c
  deviceShadow(ctx, 0, 3.5, 6, "rgba(0,0,0,0.38)")
  circle(ctx, 50, 50, 46)
  ctx.fill()
  deviceShadow(ctx, 0, 0.8, 1.2, "rgba(0,0,0,0.3)")
  circle(ctx, 50, 50, 46)
  ctx.fill()
  ctx.restore()
  circle(ctx, 50, 50, 46)
  ctx.fillStyle = radial(ctx, 50, 50, 46, [
    [0, cLight],
    [0.89, cLight],
    [0.94, c],
    [1, cDark],
  ])
  ctx.fill()
  ctx.fillStyle = radial(ctx, 50, 50, 46, [
    [0, "rgba(0,0,0,0)"],
    [0.88, "rgba(0,0,0,0)"],
    [0.905, "rgba(0,0,0,0.5)"],
    [0.94, "rgba(0,0,0,0)"],
    [0.96, "rgba(0,0,0,0)"],
    [1, "rgba(0,0,0,0.38)"],
  ])
  ctx.fill()

  const raw = (p.text ?? "").toUpperCase().slice(0, 24).trim()
  ctx.save()
  circle(ctx, 50, 50, 41.65)
  ctx.lineWidth = 0.3
  ctx.strokeStyle = "rgba(0,0,0,0.35)"
  ctx.stroke()
  circle(ctx, 50, 50, 41.5)
  ctx.fillStyle = conic(ctx, 20, 50, 50, [
    [0, L.a],
    [0.09, L.c],
    [0.2, L.a],
    [0.31, L.b],
    [0.42, L.d],
    [0.52, L.b],
    [0.62, L.a],
    [0.74, L.c],
    [0.86, L.a],
    [0.94, L.b],
    [1, L.a],
  ])
  ctx.fill()
  circle(ctx, 50, 50, 41.3)
  ctx.lineWidth = 0.4
  ctx.strokeStyle = "rgba(255,255,255,0.4)"
  ctx.stroke()
  ctx.restore()

  circle(ctx, 50, 50, 39.5)
  ctx.fillStyle = radial(ctx, 50, 50, 39.5, [
    [0, L.c],
    [0.89, L.c],
    [0.95, L.d],
    [1, L.b],
  ])
  ctx.fill()
  ctx.fillStyle = conic(ctx, 200, 50, 50, [
    [0, "rgba(255,255,255,0.25)"],
    [0.25, "rgba(0,0,0,0.15)"],
    [0.5, "rgba(255,255,255,0.25)"],
    [0.75, "rgba(0,0,0,0.15)"],
    [1, "rgba(255,255,255,0.25)"],
  ])
  ctx.fill()
  insetShadow(50, 50, 39.5, 0, 0.6, 1.0, "rgba(0,0,0,0.55)")

  circle(ctx, 50, 50, 38.65)
  ctx.lineWidth = 0.3
  ctx.strokeStyle = "rgba(0,0,0,0.28)"
  ctx.stroke()
  const lidR = 38.5
  const bx = 11.5
  const bw = 77
  const lcx = bx + 0.38 * bw
  const lcy = bx + 0.3 * bw
  circle(ctx, 50, 50, lidR)
  ctx.fillStyle = radial(ctx, lcx, lcy, Math.hypot(bx + bw - lcx, bx + bw - lcy), [
    [0, L.a],
    [0.48, L.b],
    [1, L.c],
  ])
  ctx.fill()
  ctx.fillStyle = radial(ctx, 50, 50, lidR, [
    [0, "rgba(0,0,0,0)"],
    [0.54, "rgba(0,0,0,0)"],
    [0.56, "rgba(0,0,0,0.08)"],
    [0.58, "rgba(255,255,255,0.18)"],
    [0.61, "rgba(0,0,0,0)"],
    [1, "rgba(0,0,0,0)"],
  ])
  ctx.fill()
  ctx.fillStyle = repeatingConic(ctx, 0.3, 50, 50, [
    [0, "rgba(255,255,255,0.022)"],
    [1.7, "rgba(0,0,0,0.018)"],
    [2.9, "rgba(255,255,255,0.022)"],
  ])
  ctx.fill()
  ctx.fillStyle = repeatingConic(ctx, 0.07, 50, 50, [
    [0, "rgba(0,0,0,0.028)"],
    [0.43, "rgba(255,255,255,0.028)"],
    [0.97, "rgba(0,0,0,0.028)"],
  ])
  ctx.fill()
  ctx.fillStyle = repeatingConic(ctx, 0, 50, 50, [
    [0, "rgba(255,255,255,0.045)"],
    [0.17, "rgba(0,0,0,0.03)"],
    [0.34, "rgba(255,255,255,0.045)"],
  ])
  ctx.fill()
  ctx.fillStyle = conic(ctx, 200, 50, 50, [
    [0, "rgba(255,255,255,0)"],
    [25 / 360, "rgba(255,255,255,0.22)"],
    [60 / 360, "rgba(255,255,255,0)"],
    [110 / 360, "rgba(0,0,0,0.07)"],
    [160 / 360, "rgba(255,255,255,0)"],
    [205 / 360, "rgba(255,255,255,0.17)"],
    [240 / 360, "rgba(255,255,255,0)"],
    [290 / 360, "rgba(0,0,0,0.07)"],
    [1, "rgba(255,255,255,0)"],
  ])
  ctx.fill()
  insetShadow(50, 50, lidR, 0, -0.4, 0.6, "rgba(255,255,255,0.4)")

  if (raw) {
    const repeats = Math.max(2, Math.min(8, Math.round(80 / (raw.length + 5))))
    const chars = Array.from(Array.from({ length: repeats }, () => raw + "  ✦  ").join(""))
    const pts = arc(chars, 45.8, 180, -360 / chars.length, true)
    const fs = 3.7
    const P = fs * 2.5
    const fontDev = "700 " + (fs * k).toFixed(2) + "px Unbounded, system-ui, sans-serif"
    const [lc, lx] = make()
    const glyph = createSurface(8, 8)
    const gx = context2d(glyph)
    const [asc, desc] = metrics(gx, fontDev)
    const base = (asc - desc) / 2
    const sin = Math.sin((35 * Math.PI) / 180)
    const cos = Math.cos((35 * Math.PI) / 180)
    const map = (ly: number): [number, number] => {
      const y1 = 1.25 * ly
      const z = -y1 * sin
      const s = P / (P - z)
      return [y1 * cos * s, s]
    }
    for (const q of pts) {
      if (q.c === " ") continue
      gx.font = fontDev
      const w = Math.ceil(gx.measureText(q.c).width + 4)
      const h = Math.ceil(fs * k * 2)
      if (glyph.width !== w || glyph.height !== h) {
        glyph.width = w
        glyph.height = h
      }
      gx.clearRect(0, 0, w, h)
      gx.font = fontDev
      gx.textAlign = "center"
      gx.textBaseline = "alphabetic"
      gx.fillStyle = printColor
      gx.fillText(q.c, w / 2, h / 2 + base)
      lx.save()
      lx.translate(q.x, q.y)
      lx.rotate((q.r * Math.PI) / 180)
      for (let j = 0; j < h; j++) {
        const [yt] = map((j - h / 2) / k)
        const [yb] = map((j + 1 - h / 2) / k)
        const [, s] = map((j + 0.5 - h / 2) / k)
        const dw = (w / k) * s
        lx.drawImage(glyph, 0, j, w, 1, -dw / 2, yt, dw, (yb - yt) * 1.04)
      }
      lx.restore()
    }
    lx.globalCompositeOperation = "destination-in"
    lx.fillStyle = radial(lx, 50, 50, 50, [
      [0, "#000"],
      [0.912, "#000"],
      [0.92, "rgba(0,0,0,0)"],
      [1, "rgba(0,0,0,0)"],
    ])
    lx.fillRect(0, 0, 100, 100)
    ctx.save()
    ctx.setTransform(1, 0, 0, 1, 0, 0)
    ctx.globalAlpha = 0.88
    ctx.drawImage(lc, 0, 0)
    ctx.restore()
  }

  const lidRaw = (p.lidText ?? "").toUpperCase().slice(0, 32).trim()
  if (lidRaw) {
    const chars = Array.from(lidRaw)
    const step = (2.25 / 35.2) * (180 / Math.PI)
    const pts = arc(chars, 35.2, 180 + ((chars.length - 1) * step) / 2, -step, true)
    const fs = 2.7
    const fontDev = "700 " + (fs * k).toFixed(2) + "px Inter, system-ui, sans-serif"
    const [lc, lx] = make()
    const [asc, desc] = metrics(lx, fontDev)
    const base = (asc - desc) / 2 / k
    lx.textAlign = "center"
    lx.textBaseline = "alphabetic"
    for (const pass of [0, 1]) {
      for (const q of pts) {
        if (q.c === " ") continue
        lx.save()
        lx.translate(q.x, q.y)
        lx.rotate((q.r * Math.PI) / 180)
        lx.scale(1 / k, 1 / k)
        lx.font = fontDev
        lx.fillStyle = pass === 0 ? "rgba(255,255,255,0.9)" : L.d
        lx.fillText(q.c, 0, (base + (pass === 0 ? 0.28 : 0)) * k)
        lx.restore()
      }
    }
    ctx.save()
    ctx.setTransform(1, 0, 0, 1, 0, 0)
    ctx.globalAlpha = 0.62
    ctx.drawImage(lc, 0, 0)
    ctx.restore()
  }

  {
    const [lc, lx] = make()
    circle(lx, 50, 50, 46)
    lx.fillStyle = conic(
      lx,
      140,
      50,
      50,
      p.finish === "matte"
        ? [
            [0, "rgba(255,255,255,0)"],
            [40 / 360, "rgba(255,255,255,0.08)"],
            [90 / 360, "rgba(255,255,255,0)"],
            [180 / 360, "rgba(0,0,0,0.08)"],
            [260 / 360, "rgba(255,255,255,0)"],
            [1, "rgba(255,255,255,0)"],
          ]
        : [
            [0, "rgba(255,255,255,0)"],
            [28 / 360, "rgba(255,255,255,0.26)"],
            [62 / 360, "rgba(255,255,255,0)"],
            [160 / 360, "rgba(0,0,0,0.2)"],
            [205 / 360, "rgba(255,255,255,0)"],
            [250 / 360, "rgba(255,255,255,0.2)"],
            [292 / 360, "rgba(255,255,255,0)"],
            [1, "rgba(255,255,255,0)"],
          ],
    )
    lx.fill()
    lx.globalCompositeOperation = "destination-in"
    lx.fillStyle = radial(lx, 50, 50, 46, [
      [0, "rgba(0,0,0,0)"],
      [0.895, "rgba(0,0,0,0)"],
      [0.905, "#000"],
      [1, "#000"],
    ])
    lx.fillRect(0, 0, 100, 100)
    ctx.save()
    ctx.setTransform(1, 0, 0, 1, 0, 0)
    ctx.drawImage(lc, 0, 0)
    ctx.restore()
  }

  circle(ctx, 50, 50, 41.9)
  ctx.strokeStyle = rgba(printColor, 0.32)
  ctx.lineWidth = 0.22
  ctx.stroke()
  circle(ctx, 50, 50, 45.6)
  ctx.stroke()
  const tear = P2(FLAT.TEAR)
  const open = P2(FLAT.OPEN)
  const hooks = P2(FLAT.HOOKS)
  const arch = P2(FLAT.ARCH)
  fill(ctx, tear, "#000000", 0.03)
  fill(ctx, open, "#000000", 0.045)
  stroke(ctx, tear, "#ffffff", 0.8, 0.5, { translate: [0, 0.4] })
  stroke(ctx, tear, L.d, 0.6, 0.6)
  stroke(ctx, hooks, "#ffffff", 0.7, 0.35, { translate: [0, 0.3], cap: "round" })
  stroke(ctx, hooks, L.d, 0.55, 0.35, { cap: "round" })
  stroke(ctx, arch, "#ffffff", 0.6, 0.5, { translate: [0, 0.55], cap: "round", join: "round" })
  stroke(ctx, arch, L.d, 0.2, 1.8, { cap: "round", join: "round" })
  stroke(ctx, arch, L.d, 0.45, 0.3, { translate: [0, -0.75], cap: "round" })

  const iconPath = P2(ICONS[icon])
  const out = P2(FLAT.OUT)
  const rim = P2(FLAT.RIM)
  const dome = P2(FLAT.DOME)
  const slot = P2(FLAT.SLOT)
  const tabDev = 0.054 * k
  {
    const [gc, gx] = make()
    const [tc, tx] = make()
    tx.save()
    tabT(tx)
    const tg = tx.createLinearGradient(540, 820, 20, 20)
    const tabStops: readonly Stop[] = [
      [0, T.a],
      [0.3, T.b],
      [0.5, T.a],
      [0.78, T.c],
      [1, T.b],
    ]
    for (const [o, col] of tabStops) tg.addColorStop(o, col)
    tx.fillStyle = tg
    tx.fill(out)
    stroke(tx, out, T.d, 0.75, 6.5)
    stroke(tx, rim, "#ffffff", 0.2, 24.1)
    stroke(tx, P2("M 150 386 Q 280 390 410 386"), "#ffffff", 0.35, 11.1)
    fill(tx, dome, "#000000", 0.04)
    tx.save()
    tx.clip(dome)
    const bevels: readonly Stop[] = [
      [-16, "rgba(0,0,0,0.45)"],
      [12, "rgba(255,255,255,0.5)"],
    ]
    for (const [dy, col] of bevels) {
      const [bc, bxc] = make()
      tabT(bxc)
      bxc.translate(0, dy)
      const ring = P2("M -100 -100 H 700 V 1000 H -100 Z")
      ring.addPath(dome)
      bxc.fillStyle = "#000"
      bxc.fill(ring, "evenodd")
      shadowOnly(tx, bc, 0, 0, 7 * tabDev, col)
    }
    tx.restore()
    stroke(tx, dome, T.d, 0.25, 5.6)
    stroke(tx, slot, "#ffffff", 0.55, 16.7, { translate: [0, -6] })
    stroke(tx, slot, T.d, 0.7, 7.4)
    tx.beginPath()
    tx.arc(280, 555, 71, 0, Math.PI * 2)
    tx.strokeStyle = rgba(T.d, 0.55)
    tx.lineWidth = 19.4
    tx.stroke()
    tx.beginPath()
    tx.arc(280, 548, 71, 0, Math.PI * 2)
    tx.strokeStyle = rgba("#ffffff", 0.4)
    tx.lineWidth = 6.5
    tx.stroke()
    tx.beginPath()
    tx.arc(280, 555, 56, 0, Math.PI * 2)
    tx.strokeStyle = rgba(T.d, 0.8)
    tx.lineWidth = 6.5
    tx.stroke()
    tx.globalCompositeOperation = "destination-out"
    tx.fillStyle = "#000"
    tx.fill(slot)
    tx.beginPath()
    tx.arc(280, 555, 56, 0, Math.PI * 2)
    tx.fill()
    tx.restore()
    tx.save()
    tx.globalCompositeOperation = "destination-out"
    iconT(tx)
    tx.fillStyle = "#000"
    tx.fill(iconPath)
    tx.restore()
    gx.save()
    gx.setTransform(1, 0, 0, 1, 0, 0)
    gx.drawImage(tc, 0, 0)
    gx.restore()
    gx.save()
    iconT(gx)
    gx.strokeStyle = rgba(T.d, 0.6)
    gx.lineWidth = 0.25 / 0.521
    gx.stroke(iconPath)
    gx.restore()
    ctx.save()
    ctx.setTransform(1, 0, 0, 1, 0, 0)
    ctx.shadowOffsetX = 0.45 * k
    ctx.shadowOffsetY = 1.1 * k
    ctx.shadowBlur = 0.75 * 2 * k
    ctx.shadowColor = "rgba(0,0,0,0.5)"
    ctx.drawImage(gc, 0, 0)
    ctx.restore()
  }
  {
    const [wc, wx] = make()
    wx.save()
    tabT(wx)
    const wall = (y0: number, y1: number) => {
      const grad = wx.createLinearGradient(0, y1, 0, y0)
      grad.addColorStop(0, "rgba(0,0,0,0.6)")
      grad.addColorStop(0.55, "rgba(0,0,0,0.15)")
      grad.addColorStop(1, "rgba(255,255,255,0.75)")
      return grad
    }
    wx.strokeStyle = wall(410, 641.5)
    wx.lineWidth = 20.4
    wx.stroke(slot)
    wx.beginPath()
    wx.arc(280, 555, 56, 0, Math.PI * 2)
    wx.strokeStyle = wall(499, 611)
    wx.lineWidth = 18.5
    wx.stroke()
    wx.globalCompositeOperation = "destination-in"
    wx.beginPath()
    wx.arc(280, 555, 56, 0, Math.PI * 2)
    const keep = P2(FLAT.SLOT)
    keep.addPath(P2("M 336 555 A 56 56 0 1 0 224 555 A 56 56 0 1 0 336 555 Z"))
    wx.fillStyle = "#000"
    wx.fill(keep, "nonzero")
    wx.restore()
    ctx.save()
    ctx.setTransform(1, 0, 0, 1, 0, 0)
    ctx.drawImage(wc, 0, 0)
    ctx.restore()
  }
  {
    const [, top, , bottom] = FLAT_ICON_BOX[icon]
    ctx.save()
    iconT(ctx)
    ctx.clip(iconPath)
    const grad = ctx.createLinearGradient(0, top, 0, bottom)
    grad.addColorStop(0, "rgba(0,0,0,0.6)")
    grad.addColorStop(0.55, "rgba(0,0,0,0.15)")
    grad.addColorStop(1, "rgba(255,255,255,0.75)")
    ctx.strokeStyle = grad
    ctx.lineWidth = 0.9 / 0.521
    ctx.stroke(iconPath)
    ctx.restore()
  }
  {
    const grad = ctx.createRadialGradient(
      48.1 + 0.38 * 3.8,
      48.1 + 0.35 * 3.8,
      0,
      48.1 + 0.38 * 3.8,
      48.1 + 0.35 * 3.8,
      0.75 * 3.8,
    )
    grad.addColorStop(0, L.a)
    grad.addColorStop(0.6, L.b)
    grad.addColorStop(1, L.d)
    circle(ctx, 50, 50, 1.9)
    ctx.fillStyle = grad
    ctx.fill()
    ctx.strokeStyle = rgba(L.d, 0.55)
    ctx.lineWidth = 0.3
    ctx.stroke()
    circle(ctx, 49.4, 49.4, 0.6)
    ctx.fillStyle = "rgba(255,255,255,0.35)"
    ctx.fill()
  }

  ctx.restore()
  ctx.save()
  ctx.beginPath()
  if (hasRoundRect) ctx.roundRect(0.1, 0.1, 99.8, 99.8, R - 0.1)
  else ctx.rect(0.1, 0.1, 99.8, 99.8)
  ctx.strokeStyle = "rgba(0,0,0,0.08)"
  ctx.lineWidth = 0.2
  ctx.stroke()
  ctx.restore()
}
