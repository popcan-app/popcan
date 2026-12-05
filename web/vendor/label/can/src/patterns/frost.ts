import { rgbOf, type Rgb } from "../color"
import { context2d, createSurface } from "../surface"
import type { Pattern } from "./types"

interface Hill {
  x: number
  y: number
  r: number
  e: number
  a: number
}

const mixRgb = (p: Rgb, q: Rgb, t: number): Rgb => [
  Math.round(p[0] + (q[0] - p[0]) * t),
  Math.round(p[1] + (q[1] - p[1]) * t),
  Math.round(p[2] + (q[2] - p[2]) * t),
]
const css = (c: Rgb, a = 1): string => `rgba(${c[0]},${c[1]},${c[2]},${a})`

const SPOTS: readonly (readonly [number, number])[] = [
  [0.02, 0.3],
  [0.2, 0.72],
  [0.36, 0.18],
  [0.62, 0.88],
  [0.8, 0.28],
  [0.95, 0.8],
  [0.5, 0.05],
  [0.12, 0.05],
]

export const frost: Pattern = (ctx, W, H, k, pal, rnd) => {
  const B = rgbOf(pal.base)
  const A = rgbOf(pal.a)
  const Bb = rgbOf(pal.b)
  const C = rgbOf(pal.c)
  const GW = 208
  const GH = Math.round((GW * H) / W)
  const sx = W / GW
  const sy = H / GH
  const TAU = Math.PI * 2
  const hills: Hill[] = []
  for (const [u, v] of SPOTS) {
    hills.push({
      x: (u + (rnd() - 0.5) * 0.05) * GW,
      y: (v + (rnd() - 0.5) * 0.08) * GH,
      r: (0.09 + rnd() * 0.07) * GW,
      e: 0.7 + rnd() * 0.6,
      a: (0.7 + rnd() * 0.6) * (rnd() < 0.3 ? -0.6 : 1),
    })
  }
  const ph0 = rnd() * TAU
  const ph1 = rnd() * TAU
  const ph2 = rnd() * TAU
  const ph3 = rnd() * TAU
  const F = new Float32Array((GW + 1) * (GH + 1))
  let lo = 1e9
  let hi = -1e9
  for (let j = 0; j <= GH; j++) {
    for (let i = 0; i <= GW; i++) {
      const x = i % GW
      const y = j
      const u = (x / GW) * TAU
      let f =
        0.18 * Math.sin(u * 2 + ph0 + y * 0.035) +
        0.1 * Math.sin(u * 3 - ph1 + y * 0.05) +
        0.07 * Math.sin(u * 5 + ph2 + Math.sin(y * 0.06 + ph3) * 1.5) +
        0.05 * Math.sin(u * 7 + y * 0.09 + ph3)
      for (const h of hills) {
        let dx = x - h.x
        dx -= Math.round(dx / GW) * GW
        const dy = (y - h.y) * h.e
        const d2 = (dx * dx + dy * dy) / (h.r * h.r)
        if (d2 < 10) f += h.a * Math.exp(-d2 * 0.9)
      }
      F[j * (GW + 1) + i] = f
      if (f < lo) lo = f
      if (f > hi) hi = f
    }
  }
  const sh = createSurface(GW + 2, GH + 1)
  const sc = context2d(sh)
  const img = sc.createImageData(GW + 2, GH + 1)
  const at = (i: number, j: number): number => F[Math.min(GH, Math.max(0, j)) * (GW + 1) + (((i % GW) + GW) % GW)] ?? 0
  for (let j = 0; j <= GH; j++) {
    for (let ii = 0; ii < GW + 2; ii++) {
      const i = ii - 1
      const f = (at(i, j) - lo) / (hi - lo)
      const gx = at(i + 1, j) - at(i - 1, j)
      const gy = at(i, j + 1) - at(i, j - 1)
      const light = Math.max(-1, Math.min(1, (-gx - gy) * 3))
      const m = Math.min(1, 0.2 + f * 1.1)
      const o = (j * (GW + 2) + ii) * 4
      for (let q = 0; q < 3; q++) {
        const lowQ = Bb[q] ?? 0
        let v = lowQ + ((B[q] ?? 0) - lowQ) * m
        v = light > 0 ? v + (255 - v) * light * 0.45 : v + (lowQ - v) * -light * 0.5
        img.data[o + q] = v
      }
      img.data[o + 3] = 255
    }
  }
  sc.putImageData(img, 0, 0)
  ctx.imageSmoothingEnabled = true
  ctx.drawImage(sh, 1, 0, GW, GH + 1, 0, 0, W, H + sy)

  const levels = 26
  const step = (hi - lo) / levels
  const paths: Path2D[] = []
  for (let l = 1; l < levels; l++) paths.push(new Path2D())
  const P = (i: number, j: number, i2: number, j2: number, v1: number, v2: number, t: number): [number, number] => {
    const s = (t - v1) / (v2 - v1)
    return [(i + (i2 - i) * s) * sx, (j + (j2 - j) * s) * sy]
  }
  for (let j = 0; j < GH; j++) {
    for (let i = 0; i < GW; i++) {
      const a = F[j * (GW + 1) + i] ?? 0
      const b = F[j * (GW + 1) + i + 1] ?? 0
      const c = F[(j + 1) * (GW + 1) + i + 1] ?? 0
      const d = F[(j + 1) * (GW + 1) + i] ?? 0
      const mn = Math.min(a, b, c, d)
      const mx = Math.max(a, b, c, d)
      const l0 = Math.max(1, Math.ceil((mn - lo) / step))
      const l1 = Math.min(levels - 1, Math.floor((mx - lo) / step))
      for (let l = l0; l <= l1; l++) {
        const t = lo + l * step
        const pts: [number, number][] = []
        if (a < t !== b < t) pts.push(P(i, j, i + 1, j, a, b, t))
        if (b < t !== c < t) pts.push(P(i + 1, j, i + 1, j + 1, b, c, t))
        if (c < t !== d < t) pts.push(P(i + 1, j + 1, i, j + 1, c, d, t))
        if (d < t !== a < t) pts.push(P(i, j + 1, i, j, d, a, t))
        const p = paths[l - 1]
        if (!p) continue
        for (let q = 0; q + 1 < pts.length; q += 2) {
          const [x0, y0] = pts[q] ?? [0, 0]
          const [x1, y1] = pts[q + 1] ?? [0, 0]
          p.moveTo(x0, y0)
          p.lineTo(x1, y1)
        }
      }
    }
  }
  ctx.lineCap = "round"
  ctx.lineJoin = "round"
  const accents = new Set([9, 19])
  for (let l = 1; l < levels; l++) {
    const p = paths[l - 1]
    if (!p) continue
    if (accents.has(l)) {
      ctx.strokeStyle = css(C, 0.85)
      ctx.lineWidth = k * 0.012
    } else if (l % 5 === 0) {
      ctx.strokeStyle = css(mixRgb(A, Bb, 0.1), 0.95)
      ctx.lineWidth = k * 0.011
    } else {
      ctx.strokeStyle = css(A, 0.6)
      ctx.lineWidth = k * 0.0055
    }
    ctx.stroke(p)
  }

  const cx = W / 2
  const cy = H * 0.5
  ctx.save()
  ctx.translate(cx, cy)
  ctx.scale(1, 0.55)
  const g = ctx.createRadialGradient(0, 0, 0, 0, 0, W * 0.2)
  g.addColorStop(0, css(B, 0.55))
  g.addColorStop(0.6, css(B, 0.35))
  g.addColorStop(1, css(B, 0))
  ctx.fillStyle = g
  ctx.fillRect(-W * 0.2, -W * 0.2, W * 0.4, W * 0.4)
  ctx.restore()
}
