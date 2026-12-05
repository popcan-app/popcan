import type { Pattern } from "./types"

const hx = (h: string): number[] => [1, 3, 5].map((i) => Number.parseInt(h.slice(i, i + 2), 16))

const mix = (p: string, q: string, t: number, a = 1): string => {
  const A = hx(p)
  const B = hx(q)
  return `rgba(${A.map((v, i) => Math.round(v + ((B[i] ?? 0) - v) * t)).join(",")},${a})`
}

const petal = (L: number, w: number, notch: boolean): Path2D => {
  const p = new Path2D()
  p.moveTo(0, 0)
  if (notch) {
    p.bezierCurveTo(w, L * 0.2, w * 1.05, L * 0.95, w * 0.35, L)
    p.quadraticCurveTo(0, L * 0.98, 0, L * 0.88)
    p.quadraticCurveTo(0, L * 0.98, -w * 0.35, L)
    p.bezierCurveTo(-w * 1.05, L * 0.95, -w, L * 0.2, 0, 0)
  } else {
    p.bezierCurveTo(w, L * 0.25, w * 0.9, L * 0.85, 0, L)
    p.bezierCurveTo(-w * 0.9, L * 0.85, -w, L * 0.25, 0, 0)
  }
  return p
}

const LAYERS: readonly [number, number, number][] = [
  [7, 2.0, 2.8],
  [9, 1.0, 1.55],
  [10, 0.45, 0.85],
]

export const bloom: Pattern = (ctx, W, H, k, pal, rnd) => {
  const cx = W / 2
  const cy = H * 0.5
  const back = (x: number): number => {
    const d = Math.abs(x - cx)
    return Math.min(d, W - d) / (W / 2)
  }

  const g = ctx.createLinearGradient(0, 0, 0, H)
  g.addColorStop(0, mix(pal.base, pal.b, 0.3))
  g.addColorStop(0.5, pal.base)
  g.addColorStop(1, mix(pal.base, pal.b, 0.45))
  ctx.fillStyle = g
  ctx.fillRect(0, 0, W, H)
  const side = ctx.createLinearGradient(0, 0, W, 0)
  for (let i = 0; i <= 8; i++) {
    const t = (1 + Math.cos((i / 8) * Math.PI * 2)) / 2
    side.addColorStop(i / 8, mix(pal.b, pal.b, 0, 0.28 * t))
  }
  ctx.fillStyle = side
  ctx.fillRect(0, 0, W, H)

  const each = (x: number, R: number, fn: (px: number) => void): void => {
    for (const o of [-W, 0, W]) if (x + o + R > 0 && x + o - R < W) fn(x + o)
  }

  const flower = (x: number, y: number, R: number, layer: number): void => {
    const n = 5 + Math.floor(rnd() * 4)
    const rot = rnd() * Math.PI * 2
    const notch = rnd() < 0.45
    const wr = notch ? 0.42 + rnd() * 0.15 : 0.3 + rnd() * 0.18
    const outline = layer === 2 && rnd() < 0.3
    const shape = petal(R, R * wr, notch)
    const inner = petal(R * 0.6, R * wr * 0.5, false)
    const second = rnd() < 0.6 && !outline
    const toneSets: [string, string][] = [
      [mix(pal.b, pal.base, 0.15, 0.75), mix(pal.b, pal.base, 0.45, 0.75)],
      [mix(pal.b, pal.base, 0.35), mix(pal.base, pal.a, 0.55)],
      [mix(pal.base, pal.a, 0.45), mix(pal.a, pal.c, 0.6)],
    ]
    const [tone0 = "", tone1 = ""] = toneSets[layer] ?? []
    each(x, R, (px) => {
      ctx.save()
      ctx.translate(px, y)
      ctx.rotate(rot)
      if (layer > 0 && !outline) {
        ctx.fillStyle = mix(pal.b, pal.b, 0, 0.35)
        for (let i = 0; i < n; i++) {
          ctx.save()
          ctx.rotate((i / n) * Math.PI * 2)
          ctx.translate(R * 0.025, R * 0.06)
          ctx.fill(shape)
          ctx.restore()
        }
      }
      const lg = ctx.createLinearGradient(0, 0, 0, R)
      lg.addColorStop(0, tone0)
      lg.addColorStop(1, tone1)
      for (let i = 0; i < n; i++) {
        ctx.save()
        ctx.rotate((i / n) * Math.PI * 2)
        if (outline) {
          ctx.strokeStyle = mix(pal.c, pal.c, 0, 0.9)
          ctx.lineWidth = Math.max(1, R * 0.03)
          ctx.stroke(shape)
          ctx.lineWidth = Math.max(1, R * 0.018)
          ctx.stroke(inner)
        } else {
          ctx.fillStyle = lg
          ctx.fill(shape)
          if (layer > 0) {
            ctx.fillStyle = mix(pal.c, pal.c, 0, layer === 2 ? 0.28 : 0.14)
            ctx.fill(inner)
          }
        }
        ctx.restore()
      }
      if (second) {
        ctx.rotate(Math.PI / n)
        ctx.scale(0.55, 0.55)
        const lg2 = ctx.createLinearGradient(0, 0, 0, R)
        lg2.addColorStop(0, layer === 0 ? mix(pal.b, pal.base, 0.05, 0.8) : mix(pal.b, pal.base, 0.2))
        lg2.addColorStop(
          1,
          layer === 0 ? mix(pal.b, pal.base, 0.3, 0.8) : layer === 1 ? mix(pal.base, pal.a, 0.75) : pal.c,
        )
        for (let i = 0; i < n; i++) {
          ctx.save()
          ctx.rotate((i / n) * Math.PI * 2)
          ctx.fillStyle = mix(pal.b, pal.b, 0, 0.3)
          ctx.translate(0, R * 0.05)
          ctx.fill(shape)
          ctx.translate(0, -R * 0.05)
          ctx.fillStyle = lg2
          ctx.fill(shape)
          ctx.restore()
        }
        ctx.scale(1 / 0.55, 1 / 0.55)
      }
      if (layer > 0) {
        const cr = R * (0.13 + rnd() * 0.06)
        const cg = ctx.createRadialGradient(-cr * 0.3, -cr * 0.3, 0, 0, 0, cr)
        cg.addColorStop(0, mix(pal.a, "#ffffff", 0.6))
        cg.addColorStop(1, mix(pal.b, pal.a, 0.25))
        ctx.fillStyle = cg
        ctx.beginPath()
        ctx.arc(0, 0, cr, 0, Math.PI * 2)
        ctx.fill()
        ctx.fillStyle = mix(pal.b, pal.b, 0, 0.75)
        ctx.beginPath()
        for (let i = 0; i < 10; i++) {
          const a = (i / 10) * Math.PI * 2
          const dr = cr * 0.11
          ctx.moveTo(Math.cos(a) * cr * 0.62 + dr, Math.sin(a) * cr * 0.62)
          ctx.arc(Math.cos(a) * cr * 0.62, Math.sin(a) * cr * 0.62, dr, 0, Math.PI * 2)
        }
        ctx.fill()
      }
      ctx.restore()
    })
  }

  LAYERS.forEach(([count, rmin, rmax], layer) => {
    const phase = rnd()
    for (let i = 0; i < count; i++) {
      const x = (((i + phase + rnd() * 0.5) / count) % 1) * W
      const y = H * (0.04 + rnd() * 0.92)
      const b = back(x)
      if (layer > 0 && b < 0.32 && Math.abs(y - cy) < H * 0.24) continue
      const R = (rmin + (rmax - rmin) * rnd()) * k * (0.55 + 0.7 * b)
      flower(x, y, R, layer)
    }
    if (layer === 0) {
      const wash = ctx.createLinearGradient(0, 0, W, 0)
      for (let i = 0; i <= 8; i++) {
        const t = (1 - Math.cos((i / 8) * Math.PI * 2)) / 2
        wash.addColorStop(i / 8, mix(pal.base, pal.base, 0, 0.15 + 0.35 * t))
      }
      ctx.fillStyle = wash
      ctx.fillRect(0, 0, W, H)
    }
  })

  for (let i = 0; i < 14; i++) {
    const x = rnd() * W
    const y = H * rnd()
    if (back(x) < 0.3 && Math.abs(y - cy) < H * 0.25) continue
    const L = (0.25 + rnd() * 0.3) * k
    const shape = petal(L, L * 0.38, rnd() < 0.5)
    const rot = rnd() * Math.PI * 2
    each(x, L, (px) => {
      ctx.save()
      ctx.translate(px, y)
      ctx.rotate(rot)
      ctx.fillStyle = mix(pal.b, pal.b, 0, 0.3)
      ctx.translate(L * 0.03, L * 0.06)
      ctx.fill(shape)
      ctx.translate(-L * 0.03, -L * 0.06)
      const lg = ctx.createLinearGradient(0, 0, 0, L)
      lg.addColorStop(0, mix(pal.base, pal.a, 0.5))
      lg.addColorStop(1, pal.c)
      ctx.fillStyle = lg
      ctx.fill(shape)
      ctx.restore()
    })
  }

  const v = ctx.createRadialGradient(cx, cy, 0, cx, cy, W * 0.2)
  v.addColorStop(0, mix(pal.base, pal.b, 0.25, 0.55))
  v.addColorStop(0.6, mix(pal.base, pal.b, 0.25, 0.3))
  v.addColorStop(1, mix(pal.base, pal.b, 0.25, 0))
  ctx.save()
  ctx.translate(cx, cy)
  ctx.scale(1, 0.85)
  ctx.translate(-cx, -cy)
  ctx.fillStyle = v
  ctx.fillRect(cx - W * 0.21, cy - H * 0.5, W * 0.42, H)
  ctx.restore()
}
