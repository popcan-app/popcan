import { rgbOf } from "../color"
import type { Pattern } from "./types"

const mixRgba = (h1: string, h2: string, t: number, a = 1): string => {
  const q = rgbOf(h2)
  return (
    "rgba(" +
    rgbOf(h1)
      .map((v, i) => Math.round(v + ((q[i] ?? 0) - v) * t))
      .join(",") +
    "," +
    a +
    ")"
  )
}

interface Shape {
  x: number
  y: number
  ci: number
  t: number
  s: number
  rot: number
  depth: number
  sq: number
}

export const confetti: Pattern = (ctx, W, H, k, pal, rnd) => {
  const wrap = (x: number, r: number, fn: (xx: number) => void) => {
    fn(x)
    if (x - r < 0) fn(x + W)
    if (x + r > W) fn(x - W)
  }
  const calm = (x: number, y: number) => {
    let dx = Math.abs(x - W / 2)
    dx = Math.min(dx, W - dx)
    const ex = dx / (W * 0.2)
    const ey = (y - H * 0.5) / (H * 0.24)
    const d = Math.sqrt(ex * ex + ey * ey)
    return Math.min(1, Math.max(0, (d - 0.55) / 0.6))
  }

  ctx.fillStyle = pal.base
  ctx.fillRect(0, 0, W, H)

  const vg = ctx.createLinearGradient(0, 0, 0, H)
  vg.addColorStop(0, mixRgba(pal.base, pal.c, 0.35))
  vg.addColorStop(0.45, pal.base)
  vg.addColorStop(1, mixRgba(pal.base, pal.a, 0.12))
  ctx.fillStyle = vg
  ctx.fillRect(0, 0, W, H)

  const tints = [pal.a, pal.b, pal.c]
  const tint = (i: number) => tints[i % 3] ?? pal.a
  for (let i = 0; i < 9; i++) {
    const x = (i + 0.5 + (rnd() - 0.5) * 0.6) * (W / 9)
    const y = H * (0.1 + rnd() * 0.8)
    const r = k * (0.9 + rnd() * 0.8)
    const col = tint(i)
    wrap(x, r, (xx) => {
      const g = ctx.createRadialGradient(xx, y, 0, xx, y, r)
      g.addColorStop(0, mixRgba(col, col, 0, 0.13))
      g.addColorStop(0.6, mixRgba(col, col, 0, 0.05))
      g.addColorStop(1, mixRgba(col, col, 0, 0))
      ctx.fillStyle = g
      ctx.fillRect(xx - r, y - r, r * 2, r * 2)
    })
  }

  const cell = k * 0.11
  const cols = Math.round(W / cell)
  const step = W / cols
  ctx.fillStyle = mixRgba(pal.base, pal.a, 0.22)
  for (let j = 0; j * step < H + step; j++) {
    for (let i = 0; i < cols; i++) {
      const x = i * step + (j % 2) * step * 0.5
      const y = j * step
      const r = step * 0.16 * (0.4 + 0.6 * (1 - y / H))
      if (r < 0.3) continue
      wrap(x, r, (xx) => {
        ctx.beginPath()
        ctx.arc(xx, y, r, 0, Math.PI * 2)
        ctx.fill()
      })
    }
  }

  const shapes: Shape[] = []
  const cellW = W / 23
  const cellH = H / 10
  for (let gy = 0; gy < 10; gy++) {
    for (let gx = 0; gx < 23; gx++) {
      const x = (gx + rnd()) * cellW
      const y = (gy + rnd()) * cellH
      const ci = Math.floor(rnd() * 3)
      const t = Math.floor(rnd() * 4)
      const s = k * (0.07 + rnd() * 0.07)
      const rot = rnd() * Math.PI * 2
      const depth = rnd()
      shapes.push({ x, y, ci, t, s, rot, depth, sq: rnd() })
    }
  }
  shapes.sort((p, q) => p.depth - q.depth)

  const path = (sh: Shape) => {
    const p = new Path2D()
    const s = sh.s
    if (sh.t === 0) p.rect(-s * 1.1, -s * 0.38, s * 2.2, s * 0.76)
    else if (sh.t === 1) p.arc(0, 0, s * 0.55, 0, Math.PI * 2)
    else if (sh.t === 2) {
      p.moveTo(0, -s * 0.75)
      p.lineTo(s * 0.68, s * 0.45)
      p.lineTo(-s * 0.68, s * 0.45)
      p.closePath()
    }
    return p
  }
  const squig = (sh: Shape) => {
    const p = new Path2D()
    const s = sh.s
    const n = 3
    p.moveTo(-s * 1.4, 0)
    for (let i = 0; i < n; i++) {
      const x0 = -s * 1.4 + (i * s * 2.8) / n
      const w = (s * 2.8) / n
      p.quadraticCurveTo(x0 + w / 2, (i % 2 ? 1 : -1) * s * 0.7, x0 + w, 0)
    }
    return p
  }

  for (const sh of shapes) {
    const q = calm(sh.x, sh.y)
    const alpha = 0.12 + 0.88 * q
    if (q < 0.15 && sh.depth > 0.5) continue
    const col = tint(sh.ci)
    const near = 0.55 + 0.45 * sh.depth
    const fill = mixRgba(pal.base, col, near)
    const shade = mixRgba(col, pal.ink, 0.35)
    const lite = mixRgba(col, "#ffffff", 0.45)
    const r = sh.s * 1.6
    wrap(sh.x, r, (xx) => {
      ctx.save()
      ctx.translate(xx, sh.y)
      ctx.rotate(sh.rot)
      ctx.globalAlpha = alpha * 0.22 * sh.depth
      ctx.translate(sh.s * 0.18, sh.s * 0.24)
      if (sh.t === 3) {
        ctx.strokeStyle = pal.ink
        ctx.lineWidth = sh.s * 0.34
        ctx.lineCap = "round"
        ctx.stroke(squig(sh))
      } else {
        ctx.fillStyle = pal.ink
        ctx.fill(path(sh))
      }
      ctx.translate(-sh.s * 0.18, -sh.s * 0.24)
      ctx.globalAlpha = alpha
      if (sh.t === 3) {
        ctx.strokeStyle = fill
        ctx.lineWidth = sh.s * 0.34
        ctx.lineCap = "round"
        ctx.stroke(squig(sh))
        ctx.globalAlpha = alpha * 0.55
        ctx.strokeStyle = lite
        ctx.lineWidth = sh.s * 0.1
        ctx.translate(-sh.s * 0.04, -sh.s * 0.07)
        ctx.stroke(squig(sh))
      } else {
        const p = path(sh)
        const g = ctx.createLinearGradient(-sh.s, -sh.s, sh.s, sh.s)
        g.addColorStop(0, lite)
        g.addColorStop(0.45, fill)
        g.addColorStop(1, shade)
        ctx.fillStyle = sh.depth > 0.35 ? g : fill
        ctx.fill(p)
      }
      ctx.restore()
    })
  }

  const sp = 900
  for (let i = 0; i < sp; i++) {
    const x = rnd() * W
    const y = rnd() * H
    const q = calm(x, y)
    if (q < 0.3) continue
    ctx.globalAlpha = 0.5 * q
    ctx.fillStyle = tint(i)
    const r = k * (0.008 + rnd() * 0.012)
    wrap(x, r, (xx) => {
      ctx.beginPath()
      ctx.arc(xx, y, r, 0, Math.PI * 2)
      ctx.fill()
    })
  }
  ctx.globalAlpha = 1
}
