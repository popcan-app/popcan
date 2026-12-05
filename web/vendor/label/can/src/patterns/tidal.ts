import { type Rgb, rgbOf } from "../color"
import type { Pattern } from "./types"

type Point = [number, number]

interface Term {
  n: number
  a: number
  p: number
}

interface Band {
  t: number
  y0: number
  terms: Term[]
}

const TAU = Math.PI * 2
const BLACK: Rgb = [0, 0, 0]

const mixA = (A: Rgb, B: Rgb, t: number): Rgb => [
  Math.round(A[0] + (B[0] - A[0]) * t),
  Math.round(A[1] + (B[1] - A[1]) * t),
  Math.round(A[2] + (B[2] - A[2]) * t),
]

const css = (c: Rgb, al = 1): string => `rgba(${c[0]},${c[1]},${c[2]},${al})`

export const tidal: Pattern = (ctx, W, H, k, pal, rnd) => {
  const base = rgbOf(pal.base)
  const A = rgbOf(pal.a)
  const B = rgbOf(pal.b)
  const C = rgbOf(pal.c)
  const deep = mixA(B, BLACK, 0.3)

  const sky = ctx.createLinearGradient(0, 0, 0, H * 0.3)
  sky.addColorStop(0, css(mixA(base, A, 0.75)))
  sky.addColorStop(1, css(mixA(base, A, 0.3)))
  ctx.fillStyle = sky
  ctx.fillRect(0, 0, W, H)

  const front = (x: number) => {
    const d = Math.abs((((x - W / 2) % W) + W) % W)
    return Math.min(d, W - d) / (W / 2)
  }
  const xGrad = (c: Rgb, aSide: number, aFront: number) => {
    const g = ctx.createLinearGradient(0, 0, W, 0)
    g.addColorStop(0, css(c, aSide))
    g.addColorStop(0.28, css(c, aSide))
    g.addColorStop(0.5, css(c, aFront))
    g.addColorStop(0.72, css(c, aSide))
    g.addColorStop(1, css(c, aSide))
    return g
  }

  const N = 8
  const step = W / 256
  const bands: Band[] = []
  for (let i = 0; i < N; i++) {
    const t = i / (N - 1)
    const y0 = H * (0.1 + 0.84 * t)
    const terms: Term[] = [
      { n: 1 + (i % 2), a: k * (0.1 + rnd() * 0.12), p: rnd() * TAU },
      { n: 3 + (i % 3), a: k * (0.07 + rnd() * 0.06), p: rnd() * TAU },
      { n: 7 + i, a: k * 0.018, p: rnd() * TAU },
    ]
    bands.push({ t, y0, terms })
  }
  const yAt = (b: Band, x: number) => {
    let y = b.y0
    for (const q of b.terms) y += Math.sin((x / W) * TAU * q.n + q.p) * q.a
    return y
  }
  const trace = (pts: Point[], dy = 0) => {
    pts.forEach((p, j) => (j ? ctx.lineTo(p[0], p[1] + dy) : ctx.moveTo(p[0], p[1] + dy)))
  }

  bands.forEach((b, i) => {
    const pts: Point[] = []
    for (let x = 0; x <= W + 0.5; x += step) pts.push([x, yAt(b, x)])
    let minY = Infinity
    for (const p of pts) minY = Math.min(minY, p[1])
    const shade = Math.pow(b.t, 0.85)
    const lift = i % 2 ? 0.12 : 0
    const top = mixA(mixA(mixA(base, A, 0.45), B, shade * 0.85), A, lift)
    const bot = mixA(mixA(base, deep, Math.min(1, shade + 0.3)), B, 0.2)
    const sp = (H * 0.84) / (N - 1)
    const crestTerm = b.terms[1] ?? { n: 0, a: 0, p: 0 }

    ctx.beginPath()
    trace(pts, -k * 0.05)
    ctx.lineTo(W, H)
    ctx.lineTo(0, H)
    ctx.closePath()
    ctx.fillStyle = xGrad(deep, 0.22, 0.1)
    ctx.fill()

    const lg = ctx.createLinearGradient(0, minY, 0, minY + sp * 1.6)
    lg.addColorStop(0, css(top))
    lg.addColorStop(1, css(bot))
    ctx.beginPath()
    trace(pts)
    ctx.lineTo(W, H)
    ctx.lineTo(0, H)
    ctx.closePath()
    ctx.fillStyle = lg
    ctx.fill()

    ctx.beginPath()
    trace(pts)
    for (let j = pts.length - 1; j >= 0; j--) {
      const p = pts[j]
      if (!p) continue
      const crest = 0.5 + 0.5 * Math.sin((p[0] / W) * TAU * crestTerm.n + crestTerm.p + 1.2)
      ctx.lineTo(p[0], p[1] + k * (0.025 + 0.06 * crest * crest))
    }
    ctx.closePath()
    ctx.fillStyle = xGrad(mixA(A, C, 0.5), 0.35 - 0.12 * b.t, 0.14)
    ctx.fill()

    ctx.lineJoin = "round"
    ctx.strokeStyle = xGrad(C, 0.95 - 0.3 * b.t, 0.35)
    ctx.lineWidth = k * 0.018
    ctx.beginPath()
    trace(pts)
    ctx.stroke()
    ctx.strokeStyle = xGrad(C, 0.4, 0.12)
    ctx.lineWidth = k * 0.007
    ctx.beginPath()
    pts.forEach((p, j) => {
      const y = p[1] + k * (0.11 + 0.035 * Math.sin((p[0] / W) * TAU * (5 + i) + i))
      if (j) ctx.lineTo(p[0], y)
      else ctx.moveTo(p[0], y)
    })
    ctx.stroke()
  })

  const vig = ctx.createLinearGradient(0, H * 0.6, 0, H)
  vig.addColorStop(0, css(deep, 0))
  vig.addColorStop(1, css(deep, 0.45))
  ctx.fillStyle = vig
  ctx.fillRect(0, H * 0.6, W, H * 0.4)

  const cols = 128
  const s = W / cols
  const rows = Math.ceil((H * 0.13) / s)
  ctx.fillStyle = css(mixA(deep, BLACK, 0.3), 0.4)
  for (let r = 0; r < rows; r++) {
    const y = H - r * s - s / 2
    const rr = s * 0.45 * (1 - r / rows)
    if (rr < s * 0.04) continue
    ctx.beginPath()
    for (let c = -1; c <= cols; c++) {
      const x = (c + (r % 2) * 0.5) * s
      ctx.moveTo(x + rr, y)
      ctx.arc(x, y, rr, 0, TAU)
    }
    ctx.fill()
  }

  ctx.lineWidth = k * 0.009
  for (let i = 0; i < 44; i++) {
    const x = rnd() * W
    const y = H * (0.2 + rnd() * 0.75)
    const r = k * (0.015 + rnd() * rnd() * 0.07)
    if (front(x) < 0.38 && y > H * 0.26 && y < H * 0.74) continue
    for (const o of [-W, 0, W]) {
      const px = x + o
      if (px < -r * 2 || px > W + r * 2) continue
      const bg = ctx.createRadialGradient(px - r * 0.3, y - r * 0.3, 0, px, y, r)
      bg.addColorStop(0, css(A, 0.05))
      bg.addColorStop(1, css(A, 0.28))
      ctx.fillStyle = bg
      ctx.strokeStyle = css(C, 0.6)
      ctx.beginPath()
      ctx.arc(px, y, r, 0, TAU)
      ctx.fill()
      ctx.stroke()
      ctx.fillStyle = css(C, 0.85)
      ctx.beginPath()
      ctx.arc(px - r * 0.4, y - r * 0.4, r * 0.2, 0, TAU)
      ctx.fill()
    }
  }
}
