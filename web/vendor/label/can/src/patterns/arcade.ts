import type { Pattern } from "./types"

const hex = (h: string): [number, number, number] => {
  const n = Number.parseInt(h.slice(1), 16)
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255]
}

const mix = (c1: string, c2: string, t: number, a = 1): string => {
  const p = hex(c1)
  const q = hex(c2)
  const r = p.map((v, i) => Math.round(v + ((q[i] ?? 0) - v) * t))
  return `rgba(${r[0]},${r[1]},${r[2]},${a})`
}

const TAU = Math.PI * 2

interface Star {
  x: number
  y: number
  s: number
  col: string
  a: number
}

export const arcade: Pattern = (ctx, W, H, k, pal, rnd) => {
  const fx = W / 2
  const fy = H * 0.5
  const hy = H * 0.7
  const px = W / Math.round(W / (k * 0.03))
  const snap = (v: number): number => Math.round(v / px) * px
  const frontDist = (x: number): number => {
    const d = Math.abs(x - fx)
    return Math.min(d, W - d)
  }

  const sky = ctx.createLinearGradient(0, 0, 0, hy)
  sky.addColorStop(0, mix(pal.b, "#000000", 0.25))
  sky.addColorStop(0.35, pal.b)
  sky.addColorStop(0.75, pal.base)
  sky.addColorStop(1, mix(pal.base, pal.a, 0.55))
  ctx.fillStyle = sky
  ctx.fillRect(0, 0, W, hy + 1)

  const halo = ctx.createRadialGradient(fx, fy, 0, fx, fy, k * 1.8)
  halo.addColorStop(0, mix(pal.base, pal.c, 0.12, 0.55))
  halo.addColorStop(1, mix(pal.base, pal.c, 0.12, 0))
  ctx.fillStyle = halo
  ctx.fillRect(fx - k * 2, fy - k * 2, k * 4, k * 4)

  const sun = (x: number, y: number, r: number): void => {
    for (const xx of [x - W, x, x + W]) {
      if (xx + r * 1.6 < 0 || xx - r * 1.6 > W) continue
      const gl = ctx.createRadialGradient(xx, y, r * 0.8, xx, y, r * 1.7)
      gl.addColorStop(0, mix(pal.a, pal.base, 0.2, 0.45))
      gl.addColorStop(1, mix(pal.a, pal.base, 0.2, 0))
      ctx.fillStyle = gl
      ctx.fillRect(xx - r * 1.7, y - r * 1.7, r * 3.4, r * 3.4)
      ctx.save()
      ctx.beginPath()
      ctx.arc(xx, y, r, 0, TAU)
      ctx.clip()
      const sg = ctx.createLinearGradient(0, y - r, 0, y + r)
      sg.addColorStop(0, mix(pal.a, pal.ink, 0.65))
      sg.addColorStop(0.45, mix(pal.a, pal.ink, 0.2))
      sg.addColorStop(1, pal.a)
      ctx.fillStyle = sg
      ctx.fillRect(xx - r, y - r, r * 2, r * 2)
      ctx.fillStyle = mix(pal.base, pal.a, 0.45)
      for (let i = 0; i < 7; i++) {
        const t = i / 7
        const yy = y + r * (0.05 + t * 0.95)
        ctx.fillRect(xx - r, yy, r * 2, r * (0.025 + t * 0.07))
      }
      ctx.restore()
    }
  }
  sun(0, hy - k * 0.45, k * 1.05)

  const dTop = H * 0.5
  const rows = Math.floor((hy - dTop) / px)
  for (let r = 0; r < rows; r++) {
    const y = hy - (r + 1) * px
    const t = r / rows
    ctx.fillStyle = mix(pal.a, pal.base, 0.2, 0.22 * (1 - t))
    const step = r % 3 === 2 ? 4 : 2
    for (let x = ((r % 2) * px * step) / 2; x < W; x += px * step) ctx.fillRect(x, y, px, px)
  }

  const stars: Star[] = []
  for (let i = 0; i < 150; i++) {
    const x = snap(rnd() * W)
    const y = snap(rnd() * rnd() * hy * 0.85)
    const d = frontDist(x)
    const inLogo = d < k * 1.4 && y > H * 0.28 && y < H * 0.68
    if (inLogo && rnd() < 0.85) continue
    stars.push({
      x,
      y,
      s: rnd(),
      col: rnd() < 0.3 ? pal.c : rnd() < 0.3 ? pal.a : pal.ink,
      a: inLogo ? 0.25 : 0.4 + rnd() * 0.6,
    })
  }
  for (const st of stars) {
    for (const xx of [st.x, st.x - W, st.x + W]) {
      if (xx < -px * 3 || xx > W + px * 3) continue
      ctx.fillStyle = mix(st.col, st.col, 0, st.a)
      ctx.fillRect(xx, st.y, px, px)
      if (st.s > 0.82) {
        ctx.fillStyle = mix(st.col, st.col, 0, st.a * 0.55)
        ctx.fillRect(xx - px, st.y, px, px)
        ctx.fillRect(xx + px, st.y, px, px)
        ctx.fillRect(xx, st.y - px, px, px)
        ctx.fillRect(xx, st.y + px, px, px)
        if (st.s > 0.94) {
          ctx.fillStyle = mix(st.col, st.col, 0, st.a * 0.25)
          ctx.fillRect(xx - px * 2, st.y, px, px)
          ctx.fillRect(xx + px * 2, st.y, px, px)
          ctx.fillRect(xx, st.y - px * 2, px, px)
          ctx.fillRect(xx, st.y + px * 2, px, px)
        }
      }
    }
  }

  const skyline = (maxH: number, minW: number, maxW: number, col: string, winA: number, seedShift: number): void => {
    let x = seedShift
    const end = seedShift + W
    while (x < end) {
      let w = snap(k * (minW + rnd() * (maxW - minW)))
      if (x + w > end) w = end - x
      const c = x + w / 2
      const damp = 0.35 + 0.65 * Math.min(1, Math.pow(frontDist(((c % W) + W) % W) / (k * 1.6), 2))
      const h = snap(k * maxH * (0.3 + rnd() * 0.7) * damp) + px
      const top = hy - h
      for (const xx of [x, x - W]) {
        ctx.fillStyle = col
        ctx.fillRect(xx, top, w, h + 1)
        if (rnd() < 0.35 && w > px * 4) ctx.fillRect(xx + snap(w * 0.4), top - px * 2, px, px * 2)
        if (rnd() < 0.3 && w > px * 6) ctx.fillRect(xx + px, top - px, w - px * 2, px)
      }
      if (winA > 0) {
        const wc = rnd() < 0.5 ? pal.c : pal.a
        for (let wy = top + px * 2; wy < hy - px * 2; wy += px * 2) {
          for (let wx = x + px; wx < x + w - px; wx += px * 2) {
            if (rnd() < 0.3) {
              ctx.fillStyle = mix(wc, pal.ink, rnd() * 0.4, winA * (0.4 + rnd() * 0.6))
              for (const xx of [wx, wx - W]) ctx.fillRect(xx, wy, px, px)
            }
          }
        }
      }
      x += w
    }
  }
  skyline(0.75, 0.12, 0.3, mix(pal.b, pal.base, 0.45), 0, 0)
  skyline(0.5, 0.08, 0.22, mix(pal.b, "#000000", 0.15), 0.85, px * 3)

  const floor = ctx.createLinearGradient(0, hy, 0, H)
  floor.addColorStop(0, mix(pal.b, pal.a, 0.25))
  floor.addColorStop(0.25, pal.b)
  floor.addColorStop(1, mix(pal.b, "#000000", 0.4))
  ctx.fillStyle = floor
  ctx.fillRect(0, hy, W, H - hy)

  for (const xx of [0, W]) {
    ctx.save()
    ctx.translate(xx, hy)
    ctx.scale(1, 0.35)
    const rg = ctx.createRadialGradient(0, 0, 0, 0, 0, k * 1.6)
    rg.addColorStop(0, mix(pal.a, pal.b, 0.3, 0.55))
    rg.addColorStop(1, mix(pal.a, pal.b, 0.3, 0))
    ctx.fillStyle = rg
    ctx.fillRect(-k * 1.6, 0, k * 3.2, k * 1.6)
    ctx.restore()
  }

  const neon = (path: Path2D, col: string, w: number): void => {
    ctx.lineCap = "round"
    ctx.strokeStyle = mix(col, col, 0, 0.1)
    ctx.lineWidth = w * 7
    ctx.stroke(path)
    ctx.strokeStyle = mix(col, col, 0, 0.25)
    ctx.lineWidth = w * 3
    ctx.stroke(path)
    ctx.strokeStyle = mix(col, pal.ink, 0.45)
    ctx.lineWidth = w
    ctx.stroke(path)
  }
  const lw = k * 0.012
  const P = W / 2
  const sp = P / 7
  const fh = H - hy
  const grid = new Path2D()
  for (let j = 1; j < 15; j++) {
    const t = 1 / (1 + (j - 1) * 0.42)
    const y = hy + fh * t
    grid.moveTo(0, y)
    grid.lineTo(W, y)
  }
  for (const vp of [0, P, W]) {
    for (let j = -110; j <= 109; j++) {
      const d = (j + 0.5) * sp * 0.7
      const ylim = Math.abs(d) > P / 2 ? hy + fh * (P / 2 / Math.abs(d)) : H
      const xEnd = vp + d * ((ylim - hy) / fh)
      grid.moveTo(vp, hy)
      grid.lineTo(xEnd, ylim)
    }
  }
  ctx.save()
  ctx.beginPath()
  ctx.rect(0, hy, W, fh)
  ctx.clip()
  neon(grid, pal.a, lw)
  const fade = ctx.createLinearGradient(0, hy, 0, hy + fh * 0.42)
  fade.addColorStop(0, mix(pal.b, pal.a, 0.3, 1))
  fade.addColorStop(0.35, mix(pal.b, pal.a, 0.2, 0.7))
  fade.addColorStop(1, mix(pal.b, pal.a, 0.2, 0))
  ctx.fillStyle = fade
  ctx.fillRect(0, hy, W, fh * 0.42)
  ctx.restore()

  const hz = new Path2D()
  hz.moveTo(0, hy)
  hz.lineTo(W, hy)
  ctx.lineCap = "butt"
  ctx.strokeStyle = mix(pal.c, pal.c, 0, 0.12)
  ctx.lineWidth = lw * 10
  ctx.stroke(hz)
  ctx.strokeStyle = mix(pal.c, pal.c, 0, 0.3)
  ctx.lineWidth = lw * 4
  ctx.stroke(hz)
  ctx.strokeStyle = mix(pal.c, pal.ink, 0.5)
  ctx.lineWidth = lw * 1.2
  ctx.stroke(hz)

  const sheenN = 3
  for (let i = 0; i < sheenN; i++) {
    const cx = ((i + 0.3) / sheenN) * W
    const bw = k * (0.25 + 0.2 * (i % 2))
    for (const xx of [cx - W, cx, cx + W]) {
      const sg = ctx.createLinearGradient(xx - bw, 0, xx + bw, 0)
      sg.addColorStop(0, "rgba(255,255,255,0)")
      sg.addColorStop(0.5, "rgba(255,255,255,0.06)")
      sg.addColorStop(1, "rgba(255,255,255,0)")
      ctx.fillStyle = sg
      ctx.beginPath()
      ctx.moveTo(xx - bw - k * 0.6, 0)
      ctx.lineTo(xx + bw - k * 0.6, 0)
      ctx.lineTo(xx + bw + k * 0.6, H)
      ctx.lineTo(xx - bw + k * 0.6, H)
      ctx.closePath()
      ctx.fill()
    }
  }

  const sl = H / Math.round(H / (k * 0.028))
  ctx.fillStyle = mix(pal.b, "#000000", 0.4, 0.16)
  for (let y = 0; y < H; y += sl) ctx.fillRect(0, y, W, sl * 0.4)

  const vg = ctx.createLinearGradient(0, 0, 0, H * 0.12)
  vg.addColorStop(0, mix(pal.b, "#000000", 0.5, 0.6))
  vg.addColorStop(1, mix(pal.b, "#000000", 0.5, 0))
  ctx.fillStyle = vg
  ctx.fillRect(0, 0, W, H * 0.12)
}
