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

interface Slice {
  x: number
  y: number
  r: number
  rot: number
  n: number
  half: boolean
  hr: number
  lime: boolean
}

interface Drip {
  x: number
  w: number
  l: number
}

export const citrus: Pattern = (ctx, W, H, k, pal, rnd) => {
  const fx = W / 2
  const fy = H * 0.5
  const wraps = (x: number, r: number): number[] => {
    const out = [x]
    if (x - r < 0) out.push(x + W)
    if (x + r > W) out.push(x - W)
    return out
  }

  const g = ctx.createLinearGradient(0, 0, 0, H)
  g.addColorStop(0, mix(pal.base, pal.a, 0.25))
  g.addColorStop(0.45, pal.base)
  g.addColorStop(1, mix(pal.base, pal.a, 0.55))
  ctx.fillStyle = g
  ctx.fillRect(0, 0, W, H)

  const band = (y0: number, amp: number, cycles: number, phase: number, th: number, col: string): void => {
    ctx.beginPath()
    const steps = 96
    for (let i = 0; i <= steps; i++) {
      const x = (i / steps) * W
      const y = y0 + amp * Math.sin((i / steps) * TAU * cycles + phase)
      if (i) ctx.lineTo(x, y)
      else ctx.moveTo(x, y)
    }
    for (let i = steps; i >= 0; i--) {
      const x = (i / steps) * W
      const y = y0 + th + amp * 0.7 * Math.sin((i / steps) * TAU * cycles + phase + 0.8)
      ctx.lineTo(x, y)
    }
    ctx.closePath()
    ctx.fillStyle = col
    ctx.fill()
  }
  band(H * 0.12, k * 0.18, 2, 0.3, H * 0.16, mix(pal.b, pal.base, 0.3, 0.35))
  band(H * 0.55, k * 0.22, 3, 1.7, H * 0.22, mix(pal.b, pal.base, 0.2, 0.22))
  band(H * 0.78, k * 0.16, 2, 4.1, H * 0.3, mix(pal.a, pal.base, 0.3, 0.3))

  const sp = W / Math.round(W / (k * 0.075))
  ctx.fillStyle = mix(pal.a, pal.base, 0.15, 0.55)
  for (let y = H * 0.7, row = 0; y < H + sp; y += sp * 0.866, row++) {
    const t = Math.min(1, (y - H * 0.7) / (H * 0.3))
    const r = sp * 0.48 * t
    if (r < sp * 0.04) continue
    ctx.beginPath()
    for (let x = (row % 2) * sp * 0.5; x < W + sp; x += sp) {
      ctx.moveTo(x + r, y)
      ctx.arc(x, y, r, 0, TAU)
    }
    ctx.fill()
  }
  ctx.fillStyle = mix(pal.b, pal.base, 0.1, 0.45)
  for (let y = 0, row = 0; y < H * 0.3; y += sp * 0.866, row++) {
    const t = 1 - y / (H * 0.3)
    const r = sp * 0.36 * t
    if (r < sp * 0.04) continue
    ctx.beginPath()
    for (let x = (row % 2) * sp * 0.5; x < W + sp; x += sp) {
      ctx.moveTo(x + r, y)
      ctx.arc(x, y, r, 0, TAU)
    }
    ctx.fill()
  }

  const glow = ctx.createRadialGradient(fx, fy, 0, fx, fy, k * 1.9)
  glow.addColorStop(0, mix(pal.b, pal.base, 0.25, 0.55))
  glow.addColorStop(0.6, mix(pal.b, pal.base, 0.4, 0.25))
  glow.addColorStop(1, mix(pal.b, pal.base, 0.5, 0))
  ctx.fillStyle = glow
  ctx.fillRect(fx - k * 2, fy - k * 2, k * 4, k * 4)

  const ghost = (x: number, y: number, r: number, n: number, rot: number, a: number): void => {
    for (const xx of wraps(x, r)) {
      ctx.save()
      ctx.translate(xx, y)
      ctx.globalAlpha = a
      ctx.fillStyle = mix(pal.b, pal.base, 0.35)
      ctx.beginPath()
      ctx.arc(0, 0, r, 0, TAU)
      ctx.arc(0, 0, r * 0.9, 0, TAU, true)
      ctx.fill()
      ctx.beginPath()
      for (let i = 0; i < n; i++) {
        const a0 = rot + (i / n) * TAU
        const a1 = rot + ((i + 1) / n) * TAU
        ctx.moveTo(Math.cos((a0 + a1) / 2) * r * 0.12, Math.sin((a0 + a1) / 2) * r * 0.12)
        ctx.arc(0, 0, r * 0.82, a0 + 0.06, a1 - 0.06)
        ctx.closePath()
      }
      ctx.fill()
      ctx.restore()
    }
  }
  ghost(fx, fy, k * 1.7, 10, 0.2, 0.22)
  ghost(0, H * 0.3, k * 1.4, 9, 0.5, 0.18)
  ghost(W * 0.25, H * 0.85, k * 1.1, 9, 1.1, 0.16)
  ghost(W * 0.76, H * 0.15, k * 1.0, 8, 0.7, 0.16)

  const inCalm = (x: number, y: number, r: number): boolean => {
    let dx = Math.abs(x - fx)
    dx = Math.min(dx, W - dx)
    const ex = dx / (k * 1.25 + r)
    const ey = Math.abs(y - fy) / (H * 0.21 + r)
    return ex * ex + ey * ey < 1
  }

  const placed: Slice[] = []
  const tryPlace = (rMin: number, rMax: number, n: number, tries: number): void => {
    for (let i = 0, t = 0; i < n && t < tries; t++) {
      const r = k * (rMin + rnd() * (rMax - rMin))
      const x = rnd() * W
      const y = -r * 0.4 + rnd() * (H + r * 0.8)
      if (inCalm(x, y, r)) continue
      let ok = true
      for (const p of placed) {
        let dx = Math.abs(p.x - x)
        dx = Math.min(dx, W - dx)
        if (Math.hypot(dx, p.y - y) < (p.r + r) * 0.82) {
          ok = false
          break
        }
      }
      if (!ok) continue
      placed.push({
        x,
        y,
        r,
        rot: rnd() * TAU,
        n: 9 + Math.floor(rnd() * 3),
        half: rnd() < 0.22,
        hr: rnd() * TAU,
        lime: rnd() < 0.22,
      })
      i++
    }
  }
  tryPlace(0.55, 0.85, 7, 400)
  tryPlace(0.3, 0.5, 10, 600)
  tryPlace(0.16, 0.26, 10, 800)

  const leaf = (x: number, y: number, s: number, rot: number): void => {
    for (const xx of wraps(x, s * 1.2)) {
      ctx.save()
      ctx.translate(xx, y)
      ctx.rotate(rot)
      ctx.beginPath()
      ctx.moveTo(0, 0)
      ctx.quadraticCurveTo(s * 0.5, -s * 0.42, s, 0)
      ctx.quadraticCurveTo(s * 0.5, s * 0.42, 0, 0)
      const lg = ctx.createLinearGradient(0, -s * 0.3, 0, s * 0.3)
      lg.addColorStop(0, mix(pal.c, pal.b, 0.2))
      lg.addColorStop(1, mix(pal.c, pal.ink, 0.35))
      ctx.fillStyle = lg
      ctx.fill()
      ctx.beginPath()
      ctx.moveTo(s * 0.06, 0)
      ctx.quadraticCurveTo(s * 0.5, -s * 0.04, s * 0.92, 0)
      ctx.strokeStyle = mix(pal.c, pal.b, 0.55, 0.8)
      ctx.lineWidth = s * 0.025
      ctx.stroke()
      ctx.restore()
    }
  }
  for (const p of placed) {
    if (p.r > k * 0.4 && rnd() < 0.6) leaf(p.x, p.y, p.r * 1.25, p.rot)
  }

  const wheel = (p: Slice): void => {
    const rind = p.lime ? pal.c : pal.a
    const flesh = p.lime ? mix(pal.c, pal.b, 0.45) : pal.base
    const fleshEdge = p.lime ? pal.c : mix(pal.base, pal.a, 0.6)
    for (const x of wraps(p.x, p.r * 1.15)) {
      ctx.save()
      ctx.translate(x, p.y)
      if (p.half) {
        ctx.rotate(p.hr)
        ctx.beginPath()
        ctx.rect(-p.r * 1.3, -p.r * 1.3, p.r * 2.6, p.r * 1.3 + p.r * 0.02)
        ctx.clip()
        ctx.rotate(-p.hr)
      }
      const r = p.r
      ctx.fillStyle = mix(pal.ink, pal.a, 0.3, 0.16)
      ctx.beginPath()
      ctx.ellipse(r * 0.07, r * 0.1, r * 1.04, r * 1.04, 0, 0, TAU)
      ctx.fill()
      ctx.fillStyle = mix(pal.ink, pal.a, 0.3, 0.1)
      ctx.beginPath()
      ctx.ellipse(r * 0.12, r * 0.17, r * 1.08, r * 1.08, 0, 0, TAU)
      ctx.fill()

      const rg = ctx.createRadialGradient(-r * 0.3, -r * 0.3, r * 0.2, 0, 0, r)
      rg.addColorStop(0, mix(rind, pal.b, 0.25))
      rg.addColorStop(0.8, rind)
      rg.addColorStop(1, mix(rind, pal.ink, 0.3))
      ctx.fillStyle = rg
      ctx.beginPath()
      ctx.arc(0, 0, r, 0, TAU)
      ctx.fill()
      ctx.strokeStyle = mix(rind, pal.b, 0.5, 0.6)
      ctx.lineWidth = r * 0.018
      ctx.beginPath()
      ctx.arc(0, 0, r * 0.95, 0, TAU)
      ctx.stroke()

      const pith = r * 0.9
      ctx.fillStyle = mix(pal.b, "#ffffff", 0.3)
      ctx.beginPath()
      ctx.arc(0, 0, pith, 0, TAU)
      ctx.fill()

      const rs = r * 0.84
      const ri = r * 0.07
      const seg = ctx.createRadialGradient(0, 0, ri, 0, 0, rs)
      seg.addColorStop(0, mix(flesh, pal.b, 0.6))
      seg.addColorStop(0.5, flesh)
      seg.addColorStop(1, fleshEdge)
      ctx.fillStyle = seg
      const gap = Math.max(r * 0.02, k * 0.004)
      ctx.beginPath()
      for (let i = 0; i < p.n; i++) {
        const a0 = p.rot + (i / p.n) * TAU
        const a1 = p.rot + ((i + 1) / p.n) * TAU
        const am = (a0 + a1) / 2
        const half = (a1 - a0) / 2
        const tip = gap / Math.sin(half) + ri
        const cr = Math.min(rs * 0.12, rs * Math.sin(half) * 0.5)
        const ga = (gap + cr) / rs
        ctx.moveTo(Math.cos(am) * tip, Math.sin(am) * tip)
        const ex = rs - cr
        const sx = Math.cos(a0) * ex + Math.cos(a0 + Math.PI / 2) * gap
        const sy = Math.sin(a0) * ex + Math.sin(a0 + Math.PI / 2) * gap
        const tx = Math.cos(a1) * ex + Math.cos(a1 - Math.PI / 2) * gap
        const ty = Math.sin(a1) * ex + Math.sin(a1 - Math.PI / 2) * gap
        ctx.lineTo(sx, sy)
        ctx.quadraticCurveTo(
          Math.cos(a0 + gap / rs) * rs,
          Math.sin(a0 + gap / rs) * rs,
          Math.cos(a0 + ga) * rs,
          Math.sin(a0 + ga) * rs,
        )
        ctx.arc(0, 0, rs, a0 + ga, a1 - ga)
        ctx.quadraticCurveTo(Math.cos(a1 - gap / rs) * rs, Math.sin(a1 - gap / rs) * rs, tx, ty)
        ctx.closePath()
      }
      ctx.fill()

      if (r > k * 0.22) {
        ctx.fillStyle = mix(pal.b, "#ffffff", 0.5, 0.55)
        ctx.beginPath()
        for (let i = 0; i < p.n; i++) {
          const am = p.rot + ((i + 0.5) / p.n) * TAU
          for (let j = 0; j < 3; j++) {
            const d = rs * (0.35 + j * 0.2 + rnd() * 0.08)
            const off = (rnd() - 0.5) * 0.35
            const vx = Math.cos(am + off * (1 - j * 0.25)) * d
            const vy = Math.sin(am + off * (1 - j * 0.25)) * d
            const len = rs * 0.09
            const wd = rs * 0.022
            ctx.moveTo(vx + Math.cos(am) * len, vy + Math.sin(am) * len)
            ctx.ellipse(vx, vy, len, wd, am, 0, TAU)
          }
        }
        ctx.fill()
        if (rnd() < 0.7) {
          const sn = 1 + Math.floor(rnd() * 3)
          for (let s = 0; s < sn; s++) {
            const am = p.rot + ((Math.floor(rnd() * p.n) + 0.5) / p.n) * TAU
            const d = rs * 0.32
            const sx = Math.cos(am) * d
            const sy = Math.sin(am) * d
            ctx.save()
            ctx.translate(sx, sy)
            ctx.rotate(am)
            ctx.beginPath()
            ctx.moveTo(-r * 0.09, 0)
            ctx.quadraticCurveTo(0, -r * 0.055, r * 0.08, 0)
            ctx.quadraticCurveTo(0, r * 0.055, -r * 0.09, 0)
            ctx.fillStyle = mix(pal.b, pal.a, 0.15)
            ctx.fill()
            ctx.strokeStyle = mix(pal.a, pal.ink, 0.3, 0.45)
            ctx.lineWidth = r * 0.01
            ctx.stroke()
            ctx.restore()
          }
        }
      }
      ctx.fillStyle = mix(pal.b, "#ffffff", 0.5)
      ctx.beginPath()
      ctx.arc(0, 0, ri * 1.1, 0, TAU)
      ctx.fill()

      const sh = ctx.createLinearGradient(-r, -r, r, r)
      sh.addColorStop(0, "rgba(255,255,255,0.22)")
      sh.addColorStop(0.45, "rgba(255,255,255,0)")
      sh.addColorStop(1, mix(pal.ink, pal.a, 0.4, 0.12))
      ctx.fillStyle = sh
      ctx.beginPath()
      ctx.arc(0, 0, r, 0, TAU)
      ctx.fill()

      if (p.half) {
        ctx.rotate(p.hr)
        ctx.fillStyle = mix(pal.b, "#ffffff", 0.3, 0.9)
        ctx.fillRect(-r, -r * 0.005, r * 2, r * 0.03)
      }
      ctx.restore()
    }
  }
  placed.sort((a, b) => a.r - b.r)
  for (const p of placed) wheel(p)

  const seed = (x: number, y: number, s: number, rot: number): void => {
    for (const xx of wraps(x, s)) {
      ctx.save()
      ctx.translate(xx, y)
      ctx.rotate(rot)
      ctx.beginPath()
      ctx.moveTo(-s, 0)
      ctx.quadraticCurveTo(0, -s * 0.62, s * 0.9, 0)
      ctx.quadraticCurveTo(0, s * 0.62, -s, 0)
      ctx.fillStyle = mix(pal.b, pal.base, 0.25)
      ctx.fill()
      ctx.fillStyle = "rgba(255,255,255,0.5)"
      ctx.beginPath()
      ctx.ellipse(-s * 0.1, -s * 0.15, s * 0.45, s * 0.12, 0, 0, TAU)
      ctx.fill()
      ctx.restore()
    }
  }
  for (let i = 0, t = 0; i < 26 && t < 400; t++) {
    const x = rnd() * W
    const y = rnd() * H
    const s = k * (0.035 + rnd() * 0.03)
    if (inCalm(x, y, k * 0.15)) continue
    let hit = false
    for (const p of placed) {
      let dx = Math.abs(p.x - x)
      dx = Math.min(dx, W - dx)
      if (Math.hypot(dx, p.y - y) < p.r * 1.1) {
        hit = true
        break
      }
    }
    if (hit) continue
    seed(x, y, s, rnd() * TAU)
    i++
  }

  const dripN = 22
  const drips: Drip[] = []
  for (let i = 0; i < dripN; i++) {
    drips.push({
      x: ((i + rnd() * 0.6) / dripN) * W,
      w: k * (0.06 + rnd() * 0.08),
      l: k * (0.08 + rnd() * rnd() * 0.75),
    })
  }
  const top = H * 0.035
  const drawDrips = (col: string, dy: number, scale: number): void => {
    ctx.beginPath()
    const steps = 128
    ctx.moveTo(0, -1)
    for (let i = 0; i <= steps; i++) {
      const x = (i / steps) * W
      ctx.lineTo(x, top * scale + dy + k * 0.025 * Math.sin((i / steps) * TAU * 7))
    }
    ctx.lineTo(W, -1)
    ctx.closePath()
    ctx.fillStyle = col
    ctx.fill()
    for (const d of drips) {
      for (const xx of wraps(d.x, d.w * 2)) {
        const w = d.w * scale
        const l = d.l * scale + dy
        ctx.beginPath()
        ctx.moveTo(xx - w * 1.6, top * scale + dy - k * 0.02)
        ctx.quadraticCurveTo(xx - w * 0.5, top * scale + dy, xx - w * 0.5, top + l - w * 0.2)
        ctx.arc(xx, top + l, w * 0.62, Math.PI * 1.1, Math.PI * 1.9, true)
        ctx.quadraticCurveTo(xx + w * 0.5, top * scale + dy, xx + w * 1.6, top * scale + dy - k * 0.02)
        ctx.closePath()
        ctx.fill()
      }
    }
  }
  drawDrips(mix(pal.ink, pal.a, 0.5, 0.18), k * 0.03, 1)
  drawDrips(mix(pal.a, pal.ink, 0.12), 0, 1)
  ctx.fillStyle = "rgba(255,255,255,0.35)"
  for (const d of drips) {
    for (const xx of wraps(d.x, d.w * 2)) {
      ctx.beginPath()
      ctx.ellipse(xx - d.w * 0.22, top + d.l - d.w * 0.15, d.w * 0.12, d.w * 0.22, 0.2, 0, TAU)
      ctx.fill()
    }
  }
  const tg = ctx.createLinearGradient(0, 0, 0, top * 1.4)
  tg.addColorStop(0, mix(pal.a, pal.ink, 0.35, 0.6))
  tg.addColorStop(1, mix(pal.a, pal.ink, 0.35, 0))
  ctx.fillStyle = tg
  ctx.fillRect(0, 0, W, top * 1.4)

  const bg = ctx.createLinearGradient(0, H * 0.9, 0, H)
  bg.addColorStop(0, mix(pal.a, pal.ink, 0.3, 0))
  bg.addColorStop(1, mix(pal.a, pal.ink, 0.3, 0.45))
  ctx.fillStyle = bg
  ctx.fillRect(0, H * 0.9, W, H * 0.1)
}
