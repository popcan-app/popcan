import { rgba } from "../color"
import { context2d, createSurface } from "../surface"
import type { Pattern } from "./types"

const WIDTHS = [0.62, 0.3, 0.48, 0.22, 0.55, 0.36]

export const midnight: Pattern = (ctx, W, H, k, pal) => {
  ctx.fillStyle = pal.base
  ctx.fillRect(0, 0, W, H)

  const N = 36
  const P = W / N
  const skew = H * 0.75
  const band = (x0: number, w: number, y0: number, y1: number) => {
    const s0 = (y0 / H) * skew
    const s1 = (y1 / H) * skew
    ctx.beginPath()
    ctx.moveTo(x0 - s0, y0)
    ctx.lineTo(x0 + w - s0, y0)
    ctx.lineTo(x0 + w - s1, y1)
    ctx.lineTo(x0 - s1, y1)
    ctx.closePath()
    ctx.fill()
  }
  const reps = Math.ceil(skew / W) + 1
  const each = (fn: (i: number, x: number) => void) => {
    for (let r = 0; r <= reps; r++) for (let i = 0; i < N; i++) fn(i, i * P + r * W)
  }

  each((i, x) => {
    const w = P * (WIDTHS[i % WIDTHS.length] ?? 0)
    ctx.fillStyle = rgba(i % 2 ? pal.b : pal.a, i % 2 ? 0.55 : 0.5)
    band(x, w, 0, H)
  })
  each((i, x) => {
    if (i % 3) return
    ctx.fillStyle = rgba(pal.a, 0.35)
    band(x + P * 0.7, P * 0.08, 0, H)
  })

  const sheenCycles = 3
  const sh = ctx.createLinearGradient(0, 0, W, 0)
  for (let i = 0; i <= sheenCycles * 4; i++) {
    const t = i / (sheenCycles * 4)
    const v = 0.5 + 0.5 * Math.cos(t * Math.PI * 2 * sheenCycles)
    sh.addColorStop(t, rgba(pal.c, 0.035 * v * v))
  }
  ctx.fillStyle = sh
  ctx.fillRect(0, 0, W, H)

  const vg = ctx.createLinearGradient(0, 0, 0, H)
  vg.addColorStop(0, rgba(pal.b, 0.75))
  vg.addColorStop(0.18, rgba(pal.b, 0.1))
  vg.addColorStop(0.42, rgba(pal.c, 0.03))
  vg.addColorStop(0.7, rgba(pal.b, 0.15))
  vg.addColorStop(1, rgba(pal.b, 0.85))
  ctx.fillStyle = vg
  ctx.fillRect(0, 0, W, H)

  const lw = Math.max(0.6, k * 0.007)
  const off = createSurface(W, H)
  const o = context2d(off)
  o.strokeStyle = rgba(pal.c, 1)
  o.lineWidth = lw
  o.beginPath()
  for (let r = 0; r <= reps; r++) {
    for (let i = 0; i < N; i += 4) {
      const x = i * P + r * W + P * 0.86
      o.moveTo(x, 0)
      o.lineTo(x - skew, H)
    }
  }
  o.stroke()
  o.globalCompositeOperation = "destination-in"
  const fade = o.createLinearGradient(0, 0, W, 0)
  fade.addColorStop(0, "rgba(0,0,0,0.26)")
  fade.addColorStop(0.3, "rgba(0,0,0,0.2)")
  fade.addColorStop(0.42, "rgba(0,0,0,0.06)")
  fade.addColorStop(0.58, "rgba(0,0,0,0.06)")
  fade.addColorStop(0.7, "rgba(0,0,0,0.2)")
  fade.addColorStop(1, "rgba(0,0,0,0.26)")
  o.fillStyle = fade
  o.fillRect(0, 0, W, H)
  const fy = o.createLinearGradient(0, 0, 0, H)
  fy.addColorStop(0, "rgba(0,0,0,0.5)")
  fy.addColorStop(0.3, "rgba(0,0,0,1)")
  fy.addColorStop(0.7, "rgba(0,0,0,1)")
  fy.addColorStop(1, "rgba(0,0,0,0.5)")
  o.fillStyle = fy
  o.fillRect(0, 0, W, H)
  ctx.drawImage(off, 0, 0)

  const hl = Math.max(0.5, k * 0.004)
  ctx.strokeStyle = rgba(pal.c, 0.22)
  ctx.lineWidth = hl
  ctx.beginPath()
  for (const y of [H * 0.065, H * 0.935]) {
    ctx.moveTo(0, y)
    ctx.lineTo(W, y)
  }
  ctx.stroke()
  ctx.strokeStyle = rgba(pal.c, 0.1)
  ctx.beginPath()
  for (const y of [H * 0.075, H * 0.925]) {
    ctx.moveTo(0, y)
    ctx.lineTo(W, y)
  }
  ctx.stroke()
}
