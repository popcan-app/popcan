import { rgbOf } from "../color"
import type { Pattern } from "./types"

type Wave = [number, number, number]
type Point = [number, number]

const TAU = Math.PI * 2

const mix = (p: string, q: string, t: number, a = 1): string => {
  const x = rgbOf(p)
  const y = rgbOf(q)
  const c = x.map((v, i) => Math.round(v + ((y[i] ?? 0) - v) * t))
  return `rgba(${c[0]},${c[1]},${c[2]},${a})`
}

export const sunset: Pattern = (ctx, W, H, k, pal, rnd) => {
  const hz = H * 0.7
  const sky = ctx.createLinearGradient(0, 0, 0, hz)
  sky.addColorStop(0, mix(pal.b, "#000000", 0.25))
  sky.addColorStop(0.22, pal.b)
  sky.addColorStop(0.5, mix(pal.c, pal.b, 0.15))
  sky.addColorStop(0.72, pal.base)
  sky.addColorStop(1, mix(pal.a, pal.base, 0.25))
  ctx.fillStyle = sky
  ctx.fillRect(0, 0, W, H)

  const s = W / 128
  ctx.fillStyle = mix(pal.b, "#000000", 0.45, 0.55)
  for (let row = 0; s * row * 0.866 < H * 0.24; row++) {
    const y = s * 0.6 + row * s * 0.866
    const r = s * 0.46 * Math.pow(1 - y / (H * 0.24), 1.3)
    if (r < s * 0.04) continue
    ctx.beginPath()
    for (let i = 0; i < 128; i++) {
      const x = (i + (row % 2) * 0.5) * s
      ctx.moveTo(x + r, y)
      ctx.arc(x, y, r, 0, TAU)
    }
    ctx.fill()
  }

  for (const ox of [0, W]) {
    const halo = ctx.createRadialGradient(ox, hz, 0, ox, hz, H * 0.62)
    halo.addColorStop(0, mix(pal.a, "#ffffff", 0.2, 0.55))
    halo.addColorStop(0.45, mix(pal.a, pal.c, 0.4, 0.22))
    halo.addColorStop(1, mix(pal.c, pal.c, 0, 0))
    ctx.fillStyle = halo
    ctx.fillRect(ox - H * 0.62, 0, H * 1.24, hz)
  }

  for (let i = 0; i < 7; i++) {
    const y = hz - H * (0.018 + i * i * 0.0075)
    ctx.fillStyle = mix(pal.a, "#ffffff", 0.3, 0.1)
    ctx.fillRect(0, y, W, H * 0.004 * (7 - i) * 0.4)
  }

  const R = H * 0.36
  const cy = hz - R * 0.12
  for (const ox of [0, W]) {
    ctx.save()
    ctx.beginPath()
    ctx.arc(ox, cy, R, 0, TAU)
    ctx.clip()
    const sg = ctx.createLinearGradient(0, cy - R, 0, hz)
    sg.addColorStop(0, mix(pal.a, "#ffffff", 0.35))
    sg.addColorStop(0.45, pal.a)
    sg.addColorStop(0.8, mix(pal.base, pal.c, 0.3))
    sg.addColorStop(1, pal.c)
    ctx.fillStyle = sg
    ctx.fillRect(ox - R, cy - R, R * 2, hz - cy + R)
    const rim = ctx.createRadialGradient(ox, cy, R * 0.6, ox, cy, R)
    rim.addColorStop(0, "rgba(255,255,255,0)")
    rim.addColorStop(1, "rgba(255,255,255,0.28)")
    ctx.fillStyle = rim
    ctx.fillRect(ox - R, cy - R, R * 2, R * 2)
    ctx.fillStyle = sky
    let y = cy - R * 0.42
    for (let i = 0; y < hz; i++) {
      const g = H * (0.005 + i * 0.004)
      ctx.fillRect(ox - R, y, R * 2, g)
      y += g + H * Math.max(0.012, 0.042 - i * 0.004)
    }
    ctx.restore()
  }

  const ridge = (
    base: number,
    amp: number,
    waves: Wave[],
    color: string | CanvasGradient,
    rimColor: string | null,
  ): Point[] => {
    ctx.beginPath()
    ctx.moveTo(0, H)
    const n = 256
    const pts: Point[] = []
    for (let i = 0; i <= n; i++) {
      const x = (i / n) * W
      const t = (i / n) * TAU
      let y = base
      for (const [f, a, p] of waves) y -= amp * a * Math.sin(f * t + p)
      pts.push([x, y])
      ctx.lineTo(x, y)
    }
    ctx.lineTo(W, H)
    ctx.closePath()
    ctx.fillStyle = color
    ctx.fill()
    if (rimColor) {
      ctx.beginPath()
      pts.forEach(([x, y], i) => {
        if (i) ctx.lineTo(x, y)
        else ctx.moveTo(x, y)
      })
      ctx.strokeStyle = rimColor
      ctx.lineWidth = k * 0.025
      ctx.stroke()
    }
    return pts
  }
  const terms = (fs: number[]): Wave[] => {
    const first = fs[0] ?? 1
    return fs.map((f) => [f, (0.4 + rnd() * 0.6) * Math.pow(first / f, 0.8), rnd() * TAU])
  }

  ridge(hz - H * 0.012, H * 0.03, terms([2, 5, 9, 17]), mix(pal.c, pal.base, 0.45, 0.75), null)
  ridge(hz + H * 0.006, H * 0.03, terms([3, 7, 13, 23]), mix(pal.b, pal.c, 0.45), mix(pal.a, pal.c, 0.3, 0.6))

  const sea = ctx.createLinearGradient(0, hz, 0, H)
  sea.addColorStop(0, mix(pal.c, pal.b, 0.3))
  sea.addColorStop(1, mix(pal.b, "#000000", 0.4))
  ctx.fillStyle = sea
  ctx.fillRect(0, hz + H * 0.03, W, H)
  ridge(hz + H * 0.03, H * 0.012, terms([4, 7]), sea, null)

  for (let i = 0; i < 9; i++) {
    const y = hz + H * 0.05 + Math.pow(i / 8, 1.6) * H * 0.22
    ctx.fillStyle = mix(pal.a, pal.c, i / 9, 0.55 - i * 0.05)
    ctx.fillRect(0, y, W, H * (0.003 + i * 0.0015))
  }

  for (const ox of [0, W]) {
    for (let i = 0; i < 9; i++) {
      const y = hz + H * 0.04 + Math.pow(i / 8, 1.4) * H * 0.12
      const w = H * (0.3 - i * 0.025) * (0.8 + rnd() * 0.4)
      const th = H * (0.004 + i * 0.0012)
      ctx.fillStyle = mix(pal.a, "#ffffff", 0.2, 0.8 - i * 0.07)
      ctx.beginPath()
      ctx.roundRect(ox - w / 2, y, w, th, th / 2)
      ctx.fill()
    }
  }

  const vg = (y0: number, c0: string, c1: string): CanvasGradient => {
    const g = ctx.createLinearGradient(0, y0, 0, y0 + H * 0.12)
    g.addColorStop(0, c0)
    g.addColorStop(1, c1)
    return g
  }
  ridge(
    H * 0.84,
    H * 0.03,
    terms([2, 3, 7]),
    vg(H * 0.79, mix(pal.c, pal.b, 0.35), mix(pal.b, pal.c, 0.1)),
    mix(pal.a, pal.c, 0.35, 0.8),
  )
  ridge(
    H * 0.9,
    H * 0.028,
    terms([3, 5, 8]),
    vg(H * 0.86, mix(pal.b, pal.c, 0.3), mix(pal.b, "#000000", 0.3)),
    mix(pal.c, pal.a, 0.2, 0.7),
  )
  const last = ridge(
    H * 0.955,
    H * 0.02,
    terms([4, 6, 11]),
    vg(H * 0.93, mix(pal.b, "#000000", 0.35), mix(pal.b, "#000000", 0.6)),
    mix(pal.c, pal.b, 0.3, 0.8),
  )

  ctx.save()
  ctx.beginPath()
  ctx.moveTo(0, H)
  for (const [x, y] of last) ctx.lineTo(x, y)
  ctx.lineTo(W, H)
  ctx.clip()
  ctx.strokeStyle = mix(pal.b, pal.c, 0.25, 0.35)
  ctx.lineWidth = k * 0.012
  for (let j = 1; j < 5; j++) {
    ctx.beginPath()
    for (let i = 0; i <= 256; i++) {
      const t = (i / 256) * TAU
      const y = H * 0.955 + j * H * 0.012 + H * 0.006 * Math.sin(8 * t + j)
      if (i) ctx.lineTo((i / 256) * W, y)
      else ctx.moveTo(0, y)
    }
    ctx.stroke()
  }
  ctx.restore()
}
