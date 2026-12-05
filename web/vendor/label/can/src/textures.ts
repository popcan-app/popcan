import { ICONS, LIDS, flavourOf, type CanState, type FlavourChoice } from "./catalog"
import { lum, mix } from "./color"
import { LID_R } from "./geometry"
import { paintPattern } from "./patterns"
import { hashText, seeded, seededFrom } from "./random"
import { context2d, createSurface } from "./surface"

export const PRINT_SIZE = { width: 4096, height: 3072 } as const
export const BOTTOM_SIZE = 1024
export const LID_SIZE = 2048
export const LETTERING_BOX = { width: 1760, height: 475, centerX: 2048, centerY: 1600 } as const
export const GRAIN_SIZE = { width: 2048, height: 1536 } as const

export interface PatternCache {
  id: string
  canvas: HTMLCanvasElement
}

export function createPatternCache(): PatternCache {
  return { id: "", canvas: createSurface(1, 1) }
}

function repeatBand(ctx: CanvasRenderingContext2D, raw: string, y: number, size: number, W: number, font: string) {
  const unit = raw + "  ✦  "
  ctx.font = font.replace("SIZE", size.toFixed(1))
  const w1 = ctx.measureText(unit).width
  const n = Math.max(1, Math.round(W / w1))
  ctx.save()
  ctx.translate(0, y)
  ctx.scale(W / (w1 * n), 1)
  ctx.textBaseline = "middle"
  ctx.textAlign = "left"
  ctx.fillText(unit.repeat(n), 0, 0)
  ctx.restore()
}

export function paintPrint(canvas: HTMLCanvasElement, state: CanState, printLength: number, cache: PatternCache): void {
  const ctx = context2d(canvas)
  const W = canvas.width
  const H = canvas.height
  const k = W / (Math.PI * 2)
  const ky = H / printLength / k
  const f = flavourOf(state.flavour)
  const c = state.color
  const ink = f ? f.pal.ink : lum(c) > 0.6 ? "#18181c" : "#ffffff"
  const raw = state.text.toUpperCase().trim()
  const lidRaw = state.lidText.toUpperCase().trim()
  ctx.setTransform(1, 0, 0, 1, 0, 0)
  if (f) {
    if (cache.id !== f.id || cache.canvas.width !== W) {
      cache.canvas.width = W
      cache.canvas.height = H
      paintPattern(context2d(cache.canvas), W, H, f)
      cache.id = f.id
    }
    ctx.drawImage(cache.canvas, 0, 0)
  } else {
    const g = ctx.createLinearGradient(0, 0, 0, H)
    g.addColorStop(0, mix(c, "#000000", 0.18))
    g.addColorStop(0.18, c)
    g.addColorStop(0.85, c)
    g.addColorStop(1, mix(c, "#000000", 0.25))
    ctx.fillStyle = g
    ctx.fillRect(0, 0, W, H)
  }
  const halo = lum(ink) > 0.5 ? "rgba(0,0,0,0.35)" : "rgba(255,255,255,0.45)"
  ctx.setTransform(1, 0, 0, ky, 0, 0)
  const U = (u: number) => u * k
  const cx = W / 2
  const mid = (0.5 + printLength) / 2
  ctx.fillStyle = ink
  if (raw) {
    ctx.globalAlpha = 0.9
    repeatBand(ctx, raw, U(0.22), U(0.17), W, "700 SIZEpx Unbounded, system-ui, sans-serif")
    ctx.globalAlpha = 0.7
    repeatBand(ctx, raw, U(printLength - 0.26), U(0.1), W, "700 SIZEpx Unbounded, system-ui, sans-serif")
    ctx.globalAlpha = 1
    let size = U(0.74)
    ctx.font = "700 " + size + "px Unbounded, system-ui, sans-serif"
    const wmax = U(2.7)
    const w = ctx.measureText(raw).width
    if (w > wmax) {
      size *= wmax / w
      ctx.font = "700 " + size + "px Unbounded, system-ui, sans-serif"
    }
    ctx.textAlign = "center"
    ctx.textBaseline = "middle"
    ctx.save()
    ctx.shadowColor = halo
    ctx.shadowBlur = U(0.08)
    ctx.shadowOffsetY = U(0.02)
    ctx.fillText(raw, cx, U(mid - 0.15))
    ctx.restore()
  }
  if (f) {
    ctx.save()
    ctx.font = "700 " + U(0.17) + "px Unbounded, system-ui, sans-serif"
    if ("letterSpacing" in ctx) ctx.letterSpacing = U(0.06) + "px"
    ctx.textAlign = "center"
    ctx.textBaseline = "middle"
    ctx.shadowColor = halo
    ctx.shadowBlur = U(0.05)
    ctx.fillText(f.name.toUpperCase(), cx, U(mid + 0.24))
    ctx.restore()
  }
  ctx.globalAlpha = 0.5
  ctx.fillRect(cx - U(1.6), U(mid + 0.72), U(3.2), U(0.012))
  ctx.fillRect(cx - U(1.6), U(printLength - 0.48), U(3.2), U(0.012))
  ctx.globalAlpha = 1
  if (lidRaw) {
    ctx.font = "600 " + U(0.11) + "px Inter, system-ui, sans-serif"
    ctx.textAlign = "center"
    ctx.textBaseline = "middle"
    ctx.fillText(lidRaw, cx, U(mid + (f ? 0.5 : 0.45)))
  }
  const s = U(0.64) / 24
  ctx.save()
  ctx.translate(cx - 12 * s, U(mid - 0.9) - 12 * s)
  ctx.scale(s, s)
  const icon = new Path2D(ICONS[state.icon] ?? ICONS.spark)
  // oxlint-disable-next-line unicorn/no-array-fill-with-reference-type -- CanvasRenderingContext2D.fill, not Array.fill
  ctx.fill(icon)
  ctx.restore()
}

export interface StampPlacement {
  angle: number
  radius: number
  tilt: number
}

export function stampPlacement(text: string, halfDiag: number): StampPlacement {
  const h = hashText(text)
  return {
    angle: ((h % 3600) / 3600) * Math.PI * 2,
    radius: Math.max(0, Math.min(0.2 + (((h >>> 12) % 1000) / 1000) * 0.28, 0.6 - halfDiag)),
    tilt: ((((h >>> 22) % 1000) / 1000) * 50 - 25) * (Math.PI / 180),
  }
}

const STAMP_CELL = 9
const STAMP_LINE = 15
const STAMP_PITCH = 3.1

export function stampRows(raw: string): string[] {
  const lines: string[] = []
  for (const word of raw.split(/\s+/)) {
    const last = lines[lines.length - 1]
    if (last !== undefined && Array.from(last + " " + word).length <= 11) lines[lines.length - 1] = last + " " + word
    else lines.push(word)
  }
  return lines.slice(0, 3).map((l) => Array.from(l).slice(0, 14).join(""))
}

export function paintBottom(canvas: HTMLCanvasElement, state: CanState): void {
  const N = BOTTOM_SIZE
  const ctx = context2d(canvas)
  const L = LIDS[state.lid] ?? LIDS.silver
  ctx.setTransform(1, 0, 0, 1, 0, 0)
  ctx.fillStyle = "#ffffff"
  ctx.fillRect(0, 0, N, N)
  const rnd = seededFrom(11)
  for (let r = 3; r < N / 2; r += 1.4) {
    ctx.strokeStyle =
      rnd() > 0.5
        ? "rgba(0,0,0," + (rnd() * 0.06).toFixed(3) + ")"
        : "rgba(255,255,255," + (rnd() * 0.08).toFixed(3) + ")"
    ctx.lineWidth = 1
    ctx.beginPath()
    ctx.arc(N / 2, N / 2, r, 0, Math.PI * 2)
    ctx.stroke()
  }
  ctx.strokeStyle = "rgba(0,0,0,0.12)"
  ctx.lineWidth = 3
  for (const r of [0.3, 0.52]) {
    ctx.beginPath()
    ctx.arc(N / 2, N / 2, (r * N) / 2, 0, Math.PI * 2)
    ctx.stroke()
  }
  const raw = state.bottomText.toUpperCase().trim()
  if (!raw) return
  const rows = stampRows(raw)
  const cols = Math.max(...rows.map((l) => Array.from(l).length)) * STAMP_CELL
  const g = createSurface(cols, rows.length * STAMP_LINE)
  const gx = context2d(g)
  gx.fillStyle = "#000"
  gx.font = "bold 12px ui-monospace, Menlo, Consolas, monospace"
  gx.textBaseline = "top"
  rows.forEach((l, i) => gx.fillText(l, 0, i * STAMP_LINE + 1))
  const tw = Math.min(cols, Math.ceil(Math.max(...rows.map((l) => gx.measureText(l).width))) + 1)
  const th = g.height
  const data = gx.getImageData(0, 0, cols, th).data
  const pitch = STAMP_PITCH
  const unit = N / 2
  const halfDiag = (Math.hypot(tw, th) * pitch) / 2 / unit
  const { angle, radius, tilt } = stampPlacement(raw, halfDiag)
  ctx.save()
  ctx.translate(N / 2 + Math.cos(angle) * radius * unit, N / 2 + Math.sin(angle) * radius * unit)
  ctx.rotate(tilt)
  ctx.translate((-tw * pitch) / 2, (-th * pitch) / 2)
  ctx.fillStyle = L.stamp
  ctx.globalAlpha = 0.85
  for (let y = 0; y < th; y++)
    for (let x = 0; x < tw; x++) {
      if ((data[(y * cols + x) * 4 + 3] ?? 0) > 110) {
        ctx.beginPath()
        ctx.arc(x * pitch + pitch / 2, y * pitch + pitch / 2, pitch * 0.44, 0, Math.PI * 2)
        ctx.fill()
      }
    }
  ctx.restore()
  ctx.globalAlpha = 1
}

const toPx = (v: number) => ((v / LID_R + 1) / 2) * LID_SIZE

function softStroke(ctx: CanvasRenderingContext2D, path: Path2D, width: number, color: string, spread: number) {
  for (let i = spread; i >= 0; i--) {
    ctx.globalAlpha = i === 0 ? 1 : 0.18
    ctx.lineWidth = width + i * 3
    ctx.strokeStyle = color
    ctx.stroke(path)
  }
  ctx.globalAlpha = 1
}

function lidPath(draw: (p: Path2D, P: (x: number) => number) => void): Path2D {
  const p = new Path2D()
  draw(p, (x) => toPx(x))
  return p
}

export function paintLid(lidCanvas: HTMLCanvasElement, bumpCanvas: HTMLCanvasElement, state: CanState): void {
  const N = LID_SIZE
  const ctx = context2d(lidCanvas)
  const bump = context2d(bumpCanvas)
  const L = LIDS[state.lid] ?? LIDS.silver
  ctx.fillStyle = "#ffffff"
  ctx.fillRect(0, 0, N, N)
  const rnd = seededFrom(7)
  for (let r = 4; r < N / 2; r += 1.6) {
    ctx.strokeStyle =
      rnd() > 0.5
        ? "rgba(0,0,0," + (rnd() * 0.05).toFixed(3) + ")"
        : "rgba(255,255,255," + (rnd() * 0.08).toFixed(3) + ")"
    ctx.lineWidth = 1.2
    ctx.beginPath()
    ctx.arc(N / 2, N / 2, r, 0, Math.PI * 2)
    ctx.stroke()
  }
  bump.fillStyle = "#808080"
  bump.fillRect(0, 0, N, N)
  const ring = lidPath((p, P) => {
    p.arc(P(0), P(0), ((0.787 / LID_R) * N) / 2, 0, Math.PI * 2)
  })
  softStroke(bump, ring, 10, "#b8b8b8", 4)
  const bead = lidPath((p, P) => {
    p.moveTo(P(-0.42), P(-0.3))
    p.arc(P(0), P(-0.3), ((0.42 / LID_R) * N) / 2, Math.PI, Math.PI * 2)
    p.lineTo(P(0.31), P(0.36))
    p.arc(P(0), P(0.36), ((0.31 / LID_R) * N) / 2, 0, Math.PI)
    p.closePath()
  })
  softStroke(bump, bead, 18, "#c4c4c4", 5)
  const score = lidPath((p, P) => {
    p.moveTo(P(-0.27), P(-0.2))
    p.lineTo(P(-0.27), P(-0.4))
    p.arc(P(0), P(-0.4), ((0.27 / LID_R) * N) / 2, Math.PI, Math.PI * 2)
    p.lineTo(P(0.27), P(-0.2))
    p.quadraticCurveTo(P(0), P(-0.1), P(-0.27), P(-0.2))
    p.closePath()
  })
  softStroke(bump, score, 5, "#3a3a3a", 2)
  const inner = lidPath((p, P) => {
    p.moveTo(P(-0.23), P(-0.22))
    p.lineTo(P(-0.23), P(-0.4))
    p.arc(P(0), P(-0.4), ((0.23 / LID_R) * N) / 2, Math.PI, Math.PI * 2)
    p.lineTo(P(0.23), P(-0.22))
  })
  softStroke(bump, inner, 8, "#a8a8a8", 3)
  const lidRaw = state.lidText.toUpperCase().trim()
  if (!lidRaw) return
  const r = ((0.735 / LID_R) * N) / 2
  const step = 0.0639
  const chars = Array.from(lidRaw)
  const font = "700 " + (((0.058 / LID_R) * N) / 2).toFixed(1) + "px Inter, system-ui, sans-serif"
  const a0 = Math.PI + ((chars.length - 1) * step) / 2
  const layers: [CanvasRenderingContext2D, string, number][] = [
    [bump, "#d0d0d0", 0],
    [ctx, L.stamp, 0],
  ]
  chars.forEach((ch, i) => {
    const a = a0 - i * step
    const x = N / 2 + r * Math.sin(a)
    const y = N / 2 - r * Math.cos(a)
    for (const [cv, color, off] of layers) {
      cv.save()
      cv.translate(x, y + off)
      cv.rotate(a - Math.PI)
      cv.font = font
      cv.textAlign = "center"
      cv.textBaseline = "middle"
      cv.globalAlpha = cv === ctx ? 0.35 : 1
      cv.fillStyle = color
      cv.fillText(ch, 0, 0)
      cv.restore()
    }
  })
}

export function paintGrain(canvas: HTMLCanvasElement): void {
  canvas.width = GRAIN_SIZE.width
  canvas.height = GRAIN_SIZE.height
  const tile = createSurface(256, 256)
  const tx = context2d(tile)
  const img = tx.createImageData(256, 256)
  const rnd = seeded("grain")
  for (let i = 0; i < img.data.length; i += 4) {
    const v = 128 + (rnd() + rnd() + rnd() - 1.5) * 90
    img.data[i] = img.data[i + 1] = img.data[i + 2] = v
    img.data[i + 3] = 255
  }
  tx.putImageData(img, 0, 0)
  const gx = context2d(canvas)
  const pattern = gx.createPattern(tile, "repeat")
  if (pattern) gx.fillStyle = pattern
  gx.fillRect(0, 0, GRAIN_SIZE.width, GRAIN_SIZE.height)
}

export const THUMB_SIZE = { width: 160, height: 120 } as const
export const THUMB_SCRATCH_SIZE = { width: 640, height: 480 } as const

export function paintFlavourThumb(
  canvas: HTMLCanvasElement,
  choice: FlavourChoice,
  color: string,
  scratch: HTMLCanvasElement,
): void {
  const tx = context2d(canvas)
  const f = flavourOf(choice)
  const ox = context2d(scratch)
  if (f) paintPattern(ox, 640, 480, f)
  else {
    const g = ox.createLinearGradient(0, 0, 0, 480)
    g.addColorStop(0, mix(color, "#000000", 0.18))
    g.addColorStop(0.2, color)
    g.addColorStop(0.85, color)
    g.addColorStop(1, mix(color, "#000000", 0.25))
    ox.fillStyle = g
    ox.fillRect(0, 0, 640, 480)
  }
  tx.drawImage(scratch, 320 - 120, 60, 240, 180, 0, 0, 160, 120)
}
