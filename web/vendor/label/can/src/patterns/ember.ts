import { rgbOf } from "../color"
import type { Pattern } from "./types"

type Point = [number, number]

interface Layer {
  n: number
  tipMin: number
  tipMax: number
  w: number
  alpha: number
  c0: string
  c1: string
  calm: number
}

const TAU = Math.PI * 2

const mix = (p: string, q: string, t: number, al = 1): string => {
  const A = rgbOf(p)
  const B = rgbOf(q)
  const c = A.map((v, i) => Math.round(v + ((B[i] ?? 0) - v) * t))
  return `rgba(${c[0]},${c[1]},${c[2]},${al})`
}

export const ember: Pattern = (ctx, W, H, k, pal, rnd) => {
  const g = ctx.createLinearGradient(0, 0, 0, H)
  g.addColorStop(0, mix(pal.b, "#000000", 0.35))
  g.addColorStop(0.18, pal.b)
  g.addColorStop(0.45, pal.base)
  g.addColorStop(0.72, mix(pal.base, pal.b, 0.35))
  g.addColorStop(1, mix(pal.b, "#000000", 0.45))
  ctx.fillStyle = g
  ctx.fillRect(0, 0, W, H)

  const glow = (cx: number) => {
    const r = ctx.createRadialGradient(cx, H * 1.05, 0, cx, H * 1.05, H * 0.75)
    r.addColorStop(0, mix(pal.a, pal.base, 0.2, 0.55))
    r.addColorStop(1, mix(pal.a, pal.base, 0.5, 0))
    ctx.fillStyle = r
    ctx.fillRect(cx - H, 0, H * 2, H)
  }
  for (let i = 0; i < 4; i++) {
    const cx = (i + 0.5) * (W / 4)
    for (const o of [-W, 0, W]) glow(cx + o)
  }

  const frontDist = (x: number) => {
    const d = Math.abs((((x - W / 2) % W) + W) % W)
    return Math.min(d, W - d) / (W / 2)
  }

  const ribbon = (
    x0: number,
    tip: number,
    w0: number,
    amp: number,
    freq: number,
    ph: number,
    twist: number,
    fill: (top: number) => CanvasGradient,
    alpha: number,
  ) => {
    const n = 40
    const left: Point[] = []
    const right: Point[] = []
    const bottom = H * 1.02
    for (let i = 0; i <= n; i++) {
      const t = i / n
      const y = bottom - (bottom - tip) * t
      const sway = Math.sin(t * freq + ph) * amp * (0.25 + t) + Math.sin(t * freq * 2.3 + ph * 1.7) * amp * 0.25 * t
      const cx = x0 + sway
      const tw = 0.45 + 0.55 * Math.abs(Math.cos(t * twist + ph))
      const w = w0 * Math.pow(1 - t, 0.9) * tw + w0 * 0.02
      left.push([cx - w / 2, y])
      right.push([cx + w / 2, y])
    }
    const [first = 0, firstY = 0] = left[0] ?? []
    const [lastX = 0, lastY = 0] = left.at(-1) ?? []
    for (const o of [-W, 0, W]) {
      ctx.beginPath()
      ctx.moveTo(first + o, firstY)
      for (let i = 1; i < left.length; i++) {
        const p = left[i - 1]
        const q = left[i]
        if (!p || !q) continue
        ctx.quadraticCurveTo(p[0] + o, p[1], (p[0] + q[0]) / 2 + o, (p[1] + q[1]) / 2)
      }
      ctx.lineTo(lastX + o, lastY)
      for (let i = right.length - 1; i >= 0; i--) {
        const p = right[i]
        if (p) ctx.lineTo(p[0] + o, p[1])
      }
      ctx.closePath()
      ctx.globalAlpha = alpha
      ctx.fillStyle = fill(tip)
      ctx.fill()
    }
    ctx.globalAlpha = 1
  }

  const vgrad = (top: number, c0: string, c1: string) => {
    const lg = ctx.createLinearGradient(0, top, 0, H)
    lg.addColorStop(0, c0)
    lg.addColorStop(1, c1)
    return lg
  }

  const layers: Layer[] = [
    {
      n: 11,
      tipMin: 0.06,
      tipMax: 0.3,
      w: 0.95,
      alpha: 0.55,
      c0: mix(pal.b, pal.base, 0.35),
      c1: mix(pal.b, "#000000", 0.3),
      calm: 0.25,
    },
    {
      n: 9,
      tipMin: 0.22,
      tipMax: 0.45,
      w: 0.75,
      alpha: 0.85,
      c0: mix(pal.base, pal.a, 0.35),
      c1: mix(pal.base, pal.b, 0.45),
      calm: 0.55,
    },
    { n: 8, tipMin: 0.4, tipMax: 0.6, w: 0.55, alpha: 0.9, c0: pal.a, c1: mix(pal.a, pal.base, 0.6), calm: 0.75 },
    { n: 7, tipMin: 0.6, tipMax: 0.78, w: 0.32, alpha: 0.85, c0: pal.c, c1: mix(pal.c, pal.a, 0.7), calm: 0.88 },
  ]

  const dots = (y: number, rr: number, cols: number, s: number, shifted: boolean) => {
    for (let c = 0; c < cols; c++) {
      const x = (c + (shifted ? 0.5 : 0)) * s
      ctx.moveTo(x + rr, y)
      ctx.arc(x, y, rr, 0, TAU)
      if (shifted && c === cols - 1) {
        ctx.moveTo(x - W + rr, y)
        ctx.arc(x - W, y, rr, 0, TAU)
      }
    }
  }

  const halftone = () => {
    const cols = 128
    const s = W / cols
    ctx.fillStyle = mix(pal.b, "#000000", 0.45, 1)
    const rows = Math.ceil((H * 0.16) / s)
    for (let r = 0; r < rows; r++) {
      const y = H - r * s - s / 2
      const rr = s * 0.48 * (1 - r / rows)
      if (rr < s * 0.04) continue
      ctx.beginPath()
      dots(y, rr, cols, s, r % 2 === 1)
      ctx.globalAlpha = 0.5
      ctx.fill()
    }
    ctx.globalAlpha = 1
    const topRows = Math.ceil((H * 0.1) / s)
    ctx.fillStyle = mix(pal.b, "#000000", 0.6, 1)
    for (let r = 0; r < topRows; r++) {
      const y = r * s + s / 2
      const rr = s * 0.42 * (1 - r / topRows)
      if (rr < s * 0.04) continue
      ctx.beginPath()
      dots(y, rr, cols, s, r % 2 === 1)
      ctx.globalAlpha = 0.45
      ctx.fill()
    }
    ctx.globalAlpha = 1
  }

  layers.forEach((L, li) => {
    if (li === 2) halftone()
    const off = rnd()
    for (let i = 0; i < L.n; i++) {
      const x0 = ((i + off + (rnd() - 0.5) * 0.5) / L.n) * W
      const fd = frontDist(x0)
      let tip = H * (L.tipMin + rnd() * (L.tipMax - L.tipMin))
      if (fd < 0.35 && li > 0) tip = Math.max(tip, H * (L.calm + (0.35 - fd) * 0.3))
      const w0 = k * L.w * (0.75 + rnd() * 0.5)
      const amp = k * (0.2 + rnd() * 0.3) * Math.min(1, (H - tip) / (H * 0.55))
      const freq = 3 + rnd() * 2.5
      const ph = rnd() * TAU
      const twist = 2 + rnd() * 3
      ribbon(x0, tip, w0, amp, freq, ph, twist, (t) => vgrad(t, L.c0, L.c1), L.alpha * (fd < 0.3 && li === 0 ? 0.6 : 1))
    }
  })

  for (let i = 0; i < 70; i++) {
    const x = rnd() * W
    const y = H * (0.08 + rnd() * 0.75)
    const fd = frontDist(x)
    if (fd < 0.3 && y > H * 0.28 && y < H * 0.72) continue
    const r = k * (0.012 + rnd() * rnd() * 0.05)
    const len = r * (3 + rnd() * 4)
    const ang = -Math.PI / 2 + (rnd() - 0.5) * 0.8
    const col = rnd() < 0.5 ? pal.c : pal.a
    for (const o of [-W, 0, W]) {
      const px = x + o
      if (px < -len * 2 || px > W + len * 2) continue
      ctx.save()
      ctx.translate(px, y)
      ctx.rotate(ang)
      const sg = ctx.createRadialGradient(0, 0, 0, 0, 0, r * 3)
      sg.addColorStop(0, mix(col, col, 0, 0.35))
      sg.addColorStop(1, mix(col, col, 0, 0))
      ctx.fillStyle = sg
      ctx.beginPath()
      ctx.arc(0, 0, r * 3, 0, TAU)
      ctx.fill()
      ctx.fillStyle = col
      ctx.beginPath()
      ctx.moveTo(len, 0)
      ctx.quadraticCurveTo(0, r, -r, 0)
      ctx.quadraticCurveTo(0, -r, len, 0)
      ctx.fill()
      ctx.restore()
    }
  }
}
