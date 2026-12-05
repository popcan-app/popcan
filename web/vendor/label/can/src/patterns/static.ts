import { rgbOf } from "../color"
import { context2d, createSurface } from "../surface"
import type { Pattern } from "./types"

type Block = [x: number, y: number, w: number, h: number, r: number, f: number, kind: number]

const mix = (p: string, q: string, t: number, a = 1): string => {
  const A = rgbOf(p)
  const B = rgbOf(q)
  return `rgba(${A.map((v, i) => Math.round(v + ((B[i] ?? 0) - v) * t)).join(",")},${a})`
}

export const staticPattern: Pattern = (ctx, W, H, k, pal, rnd) => {
  const cx = W / 2
  const cy = H * 0.5
  const calm = (x: number, y: number) => {
    let dx = Math.abs(x - cx)
    dx = Math.min(dx, W - dx)
    const ex = dx / (W * 0.2)
    const ey = (y - cy) / (H * 0.2)
    return Math.min(1, Math.sqrt(ex * ex + ey * ey))
  }

  const g = ctx.createLinearGradient(0, 0, 0, H)
  g.addColorStop(0, mix(pal.base, "#000000", 0.35))
  g.addColorStop(0.5, mix(pal.base, pal.b, 0.55))
  g.addColorStop(1, mix(pal.base, "#000000", 0.4))
  ctx.fillStyle = g
  ctx.fillRect(0, 0, W, H)

  const gw = 128
  const gh = Math.round((128 * H) / W)
  const glow = createSurface(gw, gh)
  const gc = context2d(glow)
  const sx = gw / W
  const sy = gh / H

  const bands: [number, number, number][] = []
  let y = H * 0.12
  while (y < H * 0.9) {
    const h = (0.02 + rnd() * 0.12) * k
    bands.push([y, h, rnd()])
    y += h + (0.08 + rnd() * 0.35) * k
  }
  for (const [by, bh, r] of bands) {
    const mid = by + bh / 2
    const near = 1 - Math.min(1, Math.abs(mid - cy) / (H * 0.18))
    const col = r < 0.6 ? pal.b : r < 0.85 ? pal.c : pal.a
    const al = r < 0.6 ? 0.9 : 0.35 * (1 - near * 0.8)
    const lg = ctx.createLinearGradient(0, 0, W, 0)
    for (let i = 0; i <= 8; i++) {
      const v = 0.55 + 0.45 * Math.cos((i / 8) * Math.PI * 2 * 2 + r * 6.283)
      lg.addColorStop(i / 8, mix(col, pal.base, 1 - v, al))
    }
    ctx.fillStyle = lg
    ctx.fillRect(0, by, W, bh)
    if (r >= 0.6) {
      gc.fillStyle = mix(col, col, 0, 0.5 * (1 - near * 0.8))
      gc.fillRect(0, by * sy - 1, gw, Math.max(1.5, bh * sy + 2))
    }
  }

  const step = Math.max(2, 0.028 * k)
  ctx.fillStyle = "rgba(0,0,0,0.28)"
  for (let yy = 0; yy < H; yy += step) ctx.fillRect(0, yy, W, step * 0.45)

  const wrapRect = (x: number, yy: number, w: number, h: number) => {
    for (const o of [-W, 0, W]) if (x + o < W && x + o + w > 0) ctx.fillRect(x + o, yy, w, h)
  }
  const wrapStroke = (x: number, yy: number, w: number, h: number) => {
    for (const o of [-W, 0, W]) if (x + o < W && x + o + w > 0) ctx.strokeRect(x + o, yy, w, h)
  }
  const glowRect = (x: number, yy: number, w: number, h: number, col: string, a: number) => {
    gc.fillStyle = mix(col, col, 0, a)
    for (const o of [-gw, 0, gw]) gc.fillRect(x * sx + o - 1, yy * sy - 0.5, w * sx + 2, h * sy + 1)
  }

  const strips: [number, number, string, number][] = [
    [0.24, 0.05, pal.c, 0.35],
    [0.74, 0.08, pal.a, 0.4],
  ]
  for (const [gy, gh2, col, a] of strips) {
    const lg = gc.createLinearGradient(0, (gy - gh2) * gh, 0, (gy + gh2) * gh)
    lg.addColorStop(0, mix(col, col, 0, 0))
    lg.addColorStop(0.5, mix(col, col, 0, a))
    lg.addColorStop(1, mix(col, col, 0, 0))
    gc.fillStyle = lg
    gc.fillRect(0, (gy - gh2) * gh, gw, gh2 * 2 * gh)
  }

  const blocks: Block[] = []
  let tries = 0
  while (blocks.length < 34 && tries++ < 400) {
    const kind = rnd()
    const w = kind < 0.45 ? (0.6 + rnd() * 2.2) * k : (0.15 + rnd() * 0.8) * k
    const h = kind < 0.45 ? (0.012 + rnd() * 0.035) * k : (0.05 + rnd() ** 2 * 0.3) * k
    const x = rnd() * W
    const yy = H * (0.08 + rnd() * 0.84)
    const f = calm(x + w / 2, yy + h / 2)
    if (f < 0.75 && rnd() < 0.92) continue
    blocks.push([x, yy, w, h, rnd(), f, kind])
  }
  const ordered = blocks.toSorted((p, q) => p[3] * p[2] - q[3] * q[2]).toReversed()
  for (const [x, yy, w, h, r, f, kind] of ordered) {
    const fa = 0.3 + 0.7 * f
    const sh = (0.03 + r * 0.05) * k
    const col = r < 0.55 ? pal.a : pal.c
    if (kind < 0.45) {
      const lg = ctx.createLinearGradient(x, 0, x + w, 0)
      lg.addColorStop(0, mix(col, pal.base, 0, 0))
      lg.addColorStop(0.3 + r * 0.4, mix(col, "#ffffff", 0.25, 0.95 * fa))
      lg.addColorStop(1, mix(col, pal.base, 0.6, 0))
      for (const o of [-W, 0, W]) {
        ctx.save()
        ctx.translate(o, 0)
        ctx.fillStyle = lg
        ctx.fillRect(x, yy, w, h)
        ctx.restore()
      }
      glowRect(x + w * 0.15, yy, w * 0.7, h, col, 0.5 * fa)
      continue
    }
    ctx.fillStyle = mix(pal.c, pal.c, 0, 0.3 * fa)
    wrapRect(x - sh, yy - h * 0.08, w, h)
    ctx.fillStyle = mix(pal.a, pal.base, 0.2, 0.25 * fa)
    wrapRect(x + sh, yy + h * 0.1, w, h)
    if (r > 0.82) {
      ctx.strokeStyle = mix(col, "#ffffff", 0.2, 0.85 * fa)
      ctx.lineWidth = Math.max(1, 0.012 * k)
      wrapStroke(x, yy, w, h)
      ctx.fillStyle = "rgba(0,0,0,0.5)"
      wrapRect(x, yy, w, h)
      glowRect(x, yy, w, h, col, 0.25 * fa)
      continue
    }
    for (const o of [-W, 0, W]) {
      if (x + o >= W || x + o + w <= 0) continue
      const lg = ctx.createLinearGradient(0, yy, 0, yy + h)
      lg.addColorStop(0, mix(col, "#ffffff", 0.3, 0.95 * fa))
      lg.addColorStop(0.5, mix(col, pal.base, 0.1, 0.9 * fa))
      lg.addColorStop(1, mix(col, pal.base, 0.5, 0.9 * fa))
      ctx.fillStyle = lg
      ctx.fillRect(x + o, yy, w, h)
    }
    ctx.fillStyle = mix(pal.base, pal.base, 0, 0.75)
    const n = 1 + Math.floor(rnd() * 4)
    for (let s = 0; s < n; s++) wrapRect(x + rnd() * w * 0.9, yy, w * (0.02 + rnd() * 0.12), h)
    ctx.fillStyle = "rgba(0,0,0,0.3)"
    for (let yy2 = yy; yy2 < yy + h; yy2 += step) wrapRect(x, yy2, w, step * 0.4)
    glowRect(x, yy, w, h, col, 0.45 * fa)
  }

  for (let i = 0; i < 90; i++) {
    const x = rnd() * W
    const yy = H * (0.06 + rnd() * 0.88)
    if (calm(x, yy) < 0.8) continue
    ctx.fillStyle = mix(rnd() < 0.5 ? pal.a : pal.c, pal.base, rnd() * 0.5, 0.85)
    wrapRect(x, yy, (0.02 + rnd() * 0.14) * k, Math.max(1, 0.01 * k))
  }

  ctx.globalCompositeOperation = "lighter"
  ctx.globalAlpha = 0.55
  for (const o of [-W, 0, W]) ctx.drawImage(glow, o, 0, W, H)
  ctx.globalAlpha = 1
  ctx.globalCompositeOperation = "source-over"

  const cols = 128
  const cell = W / cols
  const reach = H * 0.22
  const edges: [number, string][] = [
    [0, pal.a],
    [1, pal.c],
  ]
  for (const [edge, col] of edges) {
    for (let r = 0; r * cell < reach; r++) {
      const d = (r + 0.5) * cell
      const t = 1 - d / reach
      const rad = cell * 0.5 * t ** 1.4
      if (rad < cell * 0.04) continue
      const yy = edge ? H - d : d
      const off = r % 2 ? cell / 2 : 0
      ctx.fillStyle = t > 0.5 ? mix(col, "#ffffff", (t - 0.5) * 0.4, 1) : mix(col, pal.base, (0.5 - t) * 1.2, 0.95)
      ctx.beginPath()
      for (let c = 0; c <= cols; c++) {
        const x = c * cell + off
        ctx.moveTo(x + rad, yy)
        ctx.arc(x, yy, rad, 0, Math.PI * 2)
      }
      ctx.fill()
    }
  }

  const v = ctx.createRadialGradient(cx, cy, 0, cx, cy, W * 0.24)
  v.addColorStop(0, mix(pal.base, "#000000", 0.3, 0.55))
  v.addColorStop(0.6, mix(pal.base, "#000000", 0.3, 0.3))
  v.addColorStop(1, mix(pal.base, "#000000", 0.3, 0))
  ctx.save()
  ctx.translate(cx, cy)
  ctx.scale(1, 0.9)
  ctx.translate(-cx, -cy)
  ctx.fillStyle = v
  ctx.fillRect(cx - W * 0.25, cy - H * 0.4, W * 0.5, H * 0.8)
  ctx.restore()
}
