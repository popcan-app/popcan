import { rgbOf, type Rgb } from "../color"
import type { Random } from "../random"
import { context2d, createSurface } from "../surface"
import type { Pattern } from "./types"

type Tone = [Rgb, Rgb, Rgb, Rgb, number]
type Leaf = (g: CanvasRenderingContext2D, s: number, tone: Tone, r: Random) => void

interface LayerConfig {
  n: number
  reach: number
  s0: number
  s1: number
  mon: number
  bl: number
  calm: number
  tone: Tone
}

interface Item {
  x: number
  y: number
  s: number
  kind: number
  ang: number
  v: number
  flip: number
  seed: number
}

type Vein = [[number, number], number, number]

const BLACK: Rgb = [0, 0, 0]
const TAU = Math.PI * 2

const mixRgb = (p: Rgb, q: Rgb, t: number): Rgb => [
  Math.round(p[0] + (q[0] - p[0]) * t),
  Math.round(p[1] + (q[1] - p[1]) * t),
  Math.round(p[2] + (q[2] - p[2]) * t),
]
const css = (c: Rgb, a = 1): string => `rgba(${c[0]},${c[1]},${c[2]},${a})`
const newPath = (): Path2D => new Path2D()

const monstera: Leaf = (g, s, tone, r) => {
  const o = new Path2D()
  o.moveTo(0, -0.1 * s)
  o.bezierCurveTo(-0.28 * s, 0.1 * s, -0.66 * s, 0, -0.64 * s, -0.42 * s)
  o.bezierCurveTo(-0.62 * s, -0.86 * s, -0.3 * s, -1.2 * s, 0.03 * s, -1.28 * s)
  o.bezierCurveTo(0.32 * s, -1.2 * s, 0.64 * s, -0.88 * s, 0.66 * s, -0.44 * s)
  o.bezierCurveTo(0.7 * s, 0, 0.28 * s, 0.1 * s, 0, -0.1 * s)
  o.closePath()
  const body = newPath()
  body.rect(-s, -1.4 * s, 2 * s, 1.7 * s)
  const mid = (t: number): [number, number] => [0.04 * s * t * t, -0.1 * s - 1.1 * s * t]
  const veins: Vein[] = []
  for (const side of [-1, 1]) {
    const n = 6 + Math.floor(r() * 3)
    for (let i = 0; i <= n; i++) {
      const t = 0.02 + (i / n) * 0.86
      const phi = 1.95 - t * 1.45
      veins.push([mid(t), Math.sin(phi) * side, -Math.cos(phi)])
      if (i === n) continue
      const tm = t + 0.43 / n
      const pm = 1.95 - tm * 1.45 + (r() - 0.5) * 0.12
      const [mx, my] = mid(tm)
      const dx = Math.sin(pm) * side
      const dy = -Math.cos(pm)
      const nx = -dy
      const ny = dx
      const reach = 0.64 * s * Math.sin(Math.PI * Math.min(0.95, 0.12 + tm))
      const r0 = reach * (0.32 + r() * 0.25)
      const r1 = 1.2 * s
      const w0 = 0.014 * s
      const w1 = (0.1 + r() * 0.05) * s
      if (r() < 0.85) {
        body.moveTo(mx + dx * r0 + nx * w0, my + dy * r0 + ny * w0)
        body.lineTo(mx + dx * r1 + nx * w1, my + dy * r1 + ny * w1)
        body.lineTo(mx + dx * r1 - nx * w1, my + dy * r1 - ny * w1)
        body.lineTo(mx + dx * r0 - nx * w0, my + dy * r0 - ny * w0)
        body.closePath()
      }
      if (r() < 0.6 && r0 > 0.16 * s) {
        const hr = r0 * 0.5
        const ex = 0.045 * s
        const ey = 0.018 * s
        const hx = mx + dx * hr
        const hy = my + dy * hr
        const an = Math.atan2(dy, dx)
        body.moveTo(hx + Math.cos(an) * ex, hy + Math.sin(an) * ex)
        body.ellipse(hx, hy, ex, ey, an, 0, TAU)
      }
    }
  }
  g.save()
  g.clip(o)
  const gr = g.createLinearGradient(-0.3 * s, 0, 0.3 * s, -1.25 * s)
  gr.addColorStop(0, css(tone[0]))
  gr.addColorStop(1, css(tone[1]))
  g.fillStyle = gr
  g.fill(body, "evenodd")
  g.globalCompositeOperation = "source-atop"
  g.fillStyle = css(tone[2], 0.22)
  g.fillRect(0.02 * s, -1.4 * s, s, 1.7 * s)
  g.strokeStyle = css(tone[3], tone[4] * 0.6)
  g.lineCap = "round"
  g.lineWidth = 0.011 * s
  g.beginPath()
  for (const [[x0, y0], dx, dy] of veins) {
    g.moveTo(x0, y0)
    g.quadraticCurveTo(x0 + dx * 0.4 * s, y0 + dy * 0.4 * s + 0.06 * s, x0 + dx * 0.9 * s, y0 + dy * 0.9 * s - 0.05 * s)
  }
  g.stroke()
  g.strokeStyle = css(tone[3], tone[4])
  g.lineWidth = 0.026 * s
  g.beginPath()
  g.moveTo(0, 0)
  for (let t = 0.1; t <= 1.001; t += 0.1) g.lineTo(...mid(t))
  g.stroke()
  g.globalCompositeOperation = "source-over"
  g.restore()
}

const blade: Leaf = (g, s, tone, r) => {
  const L = s * (1.7 + r() * 0.75)
  const w = s * (0.11 + r() * 0.07)
  const bend = (r() - 0.5) * L * 0.6
  const left = newPath()
  const right = newPath()
  left.moveTo(0, 0)
  left.bezierCurveTo(-w * 1.4, -L * 0.3, -w + bend * 0.6, -L * 0.75, bend, -L)
  left.quadraticCurveTo(bend * 0.5 + w * 0.1, -L * 0.5, 0, 0)
  right.moveTo(0, 0)
  right.bezierCurveTo(w * 1.4, -L * 0.3, w + bend * 0.6, -L * 0.75, bend, -L)
  right.quadraticCurveTo(bend * 0.5 + w * 0.1, -L * 0.5, 0, 0)
  const gr = g.createLinearGradient(0, 0, bend, -L)
  gr.addColorStop(0, css(tone[0]))
  gr.addColorStop(1, css(tone[1]))
  g.fillStyle = gr
  g.fill(left)
  g.fill(right)
  g.fillStyle = css(tone[2], 0.3)
  g.fill(bend > 0 ? left : right)
  g.strokeStyle = css(tone[3], tone[4] * 0.8)
  g.lineWidth = 0.014 * s
  g.beginPath()
  g.moveTo(0, 0)
  g.quadraticCurveTo(bend * 0.5 + w * 0.1, -L * 0.5, bend, -L)
  g.stroke()
}

const frond: Leaf = (g, s, tone, r) => {
  const L = s * (1.5 + r() * 0.5)
  const bend = (r() - 0.5) * L * 0.6
  const pt = (t: number): [number, number] => [bend * t * t, -L * t]
  const tan = (t: number): [number, number] => {
    const dx = 2 * bend * t
    const dy = -L
    const m = Math.hypot(dx, dy)
    return [dx / m, dy / m]
  }
  const n = 13
  const shade = newPath()
  const lit = newPath()
  for (let i = 1; i <= n; i++) {
    const t = 0.08 + (i / n) * 0.9
    const [px, py] = pt(t)
    const [tx, ty] = tan(t)
    const len = s * 0.62 * Math.sin(Math.PI * Math.min(1, 0.25 + t * 0.85)) + s * 0.08
    const lw = s * 0.05
    for (const side of [-1, 1]) {
      const ax = tx * 0.55 - ty * side * 0.84
      const ay = ty * 0.55 + tx * side * 0.84
      const ex = px + ax * len
      const ey = py + ay * len + len * 0.18
      const p = side < 0 ? shade : lit
      p.moveTo(px, py)
      p.quadraticCurveTo(px + ax * len * 0.5 + tx * lw, py + ay * len * 0.5 + ty * lw - lw, ex, ey)
      p.quadraticCurveTo(px + ax * len * 0.5 - tx * lw, py + ay * len * 0.5 - ty * lw + lw, px, py)
    }
  }
  const gr = g.createLinearGradient(0, 0, bend, -L)
  gr.addColorStop(0, css(tone[0]))
  gr.addColorStop(1, css(tone[1]))
  g.fillStyle = gr
  g.fill(lit)
  g.fill(shade)
  g.fillStyle = css(tone[2], 0.28)
  g.fill(shade)
  g.strokeStyle = css(tone[0])
  g.lineWidth = s * 0.025
  g.beginPath()
  g.moveTo(0, 0)
  g.quadraticCurveTo(0, -L * 0.5, bend, -L)
  g.stroke()
}

export const jungle: Pattern = (ctx, W, H, k, pal, rnd) => {
  const BASE = rgbOf(pal.base)
  const A = rgbOf(pal.a)
  const B = rgbOf(pal.b)
  const C = rgbOf(pal.c)
  const DEEP = mixRgb(B, BLACK, 0.45)

  const front = { x0: W * 0.31, x1: W * 0.69, y0: H * 0.28, y1: H * 0.72 }
  const hitsFront = (x: number, y: number, r: number): boolean =>
    [x - W, x, x + W].some((xx) => xx + r > front.x0 && xx - r < front.x1 && y + r > front.y0 && y - r < front.y1)

  const layer = (cfg: LayerConfig) => {
    const sr = k * (cfg.s0 + cfg.s1 * 0.5)
    const sprites = [0, 1, 2].map(() => {
      const sp = createSurface(Math.ceil(1.42 * sr), Math.ceil(1.44 * sr))
      const sg = context2d(sp)
      sg.translate(0.71 * sr, 1.32 * sr)
      let sd = 1 + Math.floor(rnd() * 2147483000)
      monstera(sg, sr, cfg.tone, () => (sd = (sd * 16807) % 2147483647) / 2147483647)
      return sp
    })
    const lens = [1.3, 2.2, 2.0]
    const items: Item[] = []
    let tries = 0
    while (items.length < cfg.n && tries++ < cfg.n * 40) {
      const x = rnd() * W
      const behind = (1 + Math.cos((x / W) * TAU)) / 2
      if (rnd() > 0.15 + 0.85 * behind) continue
      const y = H * (1.1 - cfg.reach * Math.pow(rnd(), 1.5))
      const s = k * (cfg.s0 + rnd() * cfg.s1) * (0.75 + 0.4 * (y / H))
      const q = rnd()
      const kind = q < cfg.mon ? 0 : q < cfg.mon + cfg.bl ? 1 : 2
      const ang = (rnd() - 0.5) * 1.6
      const len = s * (lens[kind] ?? 0)
      const cx = x + Math.sin(ang) * len * 0.5
      const cy = y - Math.cos(ang) * len * 0.5
      if (cfg.calm && hitsFront(cx, cy, len * cfg.calm)) continue
      items.push({
        x,
        y,
        s,
        kind,
        ang,
        v: Math.floor(rnd() * 3),
        flip: rnd() < 0.5 ? -1 : 1,
        seed: 1 + Math.floor(rnd() * 2147483000),
      })
    }
    items.sort((p, o) => p.y - o.y)
    const drawAll = (g: CanvasRenderingContext2D, m: number, ox: number, oy: number, margin: number): void => {
      const list: [Item, number][] = []
      const stems = new Path2D()
      for (const it of items) {
        for (const off of [-W, 0, W]) {
          const rr = it.s * 2.4 + margin
          if (it.x + off + rr < 0 || it.x + off - rr > W) continue
          list.push([it, it.x + off])
          if (it.y < H * 0.97) {
            const x = it.x + off
            stems.moveTo(x, it.y)
            stems.quadraticCurveTo(
              x - Math.sin(it.ang) * it.s * 0.5,
              it.y + (H - it.y) * 0.5,
              x - Math.sin(it.ang) * it.s,
              H + it.s,
            )
          }
        }
      }
      g.setTransform(m, 0, 0, m, ox, oy)
      g.strokeStyle = css(cfg.tone[0])
      g.lineWidth = sr * 0.035
      g.stroke(stems)
      for (const [it, x] of list) {
        g.setTransform(m, 0, 0, m, ox + x * m, oy + it.y * m)
        g.rotate(it.ang)
        if (it.kind === 0) {
          const f = it.s / sr
          g.scale(it.flip * f, f)
          const sprite = sprites[it.v]
          if (sprite) g.drawImage(sprite, -0.71 * sr, -1.32 * sr)
        } else {
          let sd = it.seed
          const r = () => (sd = (sd * 16807) % 2147483647) / 2147483647
          g.scale(it.flip, 1)
          ;(it.kind === 1 ? blade : frond)(g, it.s, cfg.tone, r)
        }
      }
      g.setTransform(1, 0, 0, 1, 0, 0)
    }
    return (target = ctx, tm = 1, tx = 0, ty = 0, tmargin = 0): void => drawAll(target, tm, tx, ty, tmargin)
  }

  const hm = 0.5
  const pad = 8
  const hw = Math.ceil(W * hm)
  const hh = Math.ceil(H * hm)
  const back = createSurface(hw + pad * 2, hh)
  const bc = context2d(back)
  const bg = bc.createLinearGradient(0, 0, 0, hh)
  bg.addColorStop(0, css(mixRgb(BASE, A, 0.5)))
  bg.addColorStop(0.5, css(BASE))
  bg.addColorStop(1, css(mixRgb(B, BLACK, 0.3)))
  bc.fillStyle = bg
  bc.fillRect(0, 0, back.width, hh)
  layer({
    n: 28,
    reach: 0.82,
    s0: 0.65,
    s1: 0.5,
    mon: 0.4,
    bl: 0.35,
    calm: 0,
    tone: [mixRgb(BASE, B, 0.22), mixRgb(BASE, A, 0.12), mixRgb(BASE, B, 0.35), mixRgb(BASE, A, 0.35), 0.3],
  })(bc, hm, pad, 0, pad / hm)
  bc.setTransform(hm, 0, 0, hm, pad, 0)
  const haze = bc.createLinearGradient(0, 0, 0, H)
  haze.addColorStop(0, css(mixRgb(BASE, A, 0.5), 0.5))
  haze.addColorStop(0.55, css(mixRgb(BASE, A, 0.25), 0.18))
  haze.addColorStop(1, css(BASE, 0))
  bc.fillStyle = haze
  bc.fillRect(-pad / hm, 0, W + (2 * pad) / hm, H)
  for (let i = 0; i < 4; i++) {
    const x = (i / 4 + rnd() * 0.1) * W
    const w = (0.04 + rnd() * 0.05) * W
    const sl = H * 0.3
    const gr = bc.createLinearGradient(0, 0, 0, H * 0.9)
    gr.addColorStop(0, css(C, 0.1))
    gr.addColorStop(1, css(C, 0))
    bc.fillStyle = gr
    for (const off of [-W, 0, W]) {
      bc.beginPath()
      bc.moveTo(x + off, 0)
      bc.lineTo(x + off + w, 0)
      bc.lineTo(x + off + w * 2.2 + sl, H)
      bc.lineTo(x + off + sl, H)
      bc.closePath()
      bc.fill()
    }
  }
  ctx.drawImage(back, pad, 0, hw, hh, 0, 0, W, H)
  const midL = layer({
    n: 18,
    reach: 0.75,
    s0: 0.75,
    s1: 0.55,
    mon: 0.45,
    bl: 0.3,
    calm: 0.3,
    tone: [mixRgb(BASE, B, 0.65), mixRgb(BASE, A, 0.2), DEEP, mixRgb(BASE, A, 0.6), 0.55],
  })
  const nearL = layer({
    n: 13,
    reach: 0.5,
    s0: 0.95,
    s1: 0.65,
    mon: 0.5,
    bl: 0.28,
    calm: 0.55,
    tone: [mixRgb(B, DEEP, 0.6), mixRgb(B, BASE, 0.45), mixRgb(DEEP, BLACK, 0.4), mixRgb(B, A, 0.5), 0.6],
  })
  {
    const f = 12
    const dx = k * 0.04
    const dy = k * 0.07
    const ex = k * 0.03
    const ey = k * 0.05
    const sw = Math.ceil(W / f)
    const shh = Math.ceil(H / f)
    const px = Math.ceil((dx + ex) / f) + 4
    const py = Math.ceil((dy + ey) / f) + 4
    const sc = createSurface(sw + px * 2, shh + py * 2)
    const g = context2d(sc)
    midL(g, 1 / f, px, py, px * f)
    nearL(g, 1 / f, px + ex / f, py + ey / f, px * f)
    g.globalCompositeOperation = "source-in"
    g.fillStyle = css(DEEP)
    g.fillRect(0, 0, sc.width, sc.height)
    ctx.globalAlpha = 0.5
    ctx.drawImage(sc, px - dx / f, py - dy / f, sw, shh, 0, 0, W, H)
    ctx.globalAlpha = 1
  }
  midL()
  nearL()
  const foot = ctx.createLinearGradient(0, H * 0.8, 0, H)
  foot.addColorStop(0, css(DEEP, 0))
  foot.addColorStop(1, css(DEEP, 0.6))
  ctx.fillStyle = foot
  ctx.fillRect(0, H * 0.8, W, H * 0.2)
}
