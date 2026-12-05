import { rgbOf } from "../color"
import type { Pattern } from "./types"

const mixRgba = (p: string, q: string, t: number, a = 1): string => {
  const y = rgbOf(q)
  const [r = 0, g = 0, b = 0] = rgbOf(p).map((v, i) => Math.round(v + ((y[i] ?? 0) - v) * t))
  return `rgba(${r},${g},${b},${a})`
}

const TAU = Math.PI * 2
const DIRS: readonly (readonly [number, number])[] = [
  [1, 0],
  [-1, 0],
  [0, 1],
  [0, -1],
  [1, 1],
  [-1, 1],
  [1, -1],
  [-1, -1],
]

type Cell = [number, number]
type Chip = [number, number, number, number]
interface Trace {
  pts: Cell[]
  kind: number
  end: number
}

export const circuit: Pattern = (ctx, W, H, _k, pal, rnd) => {
  const bg = ctx.createLinearGradient(0, 0, 0, H)
  bg.addColorStop(0, mixRgba(pal.base, "#000000", 0.35))
  bg.addColorStop(0.5, mixRgba(pal.base, pal.b, 0.45))
  bg.addColorStop(1, mixRgba(pal.base, "#000000", 0.35))
  ctx.fillStyle = bg
  ctx.fillRect(0, 0, W, H)

  ctx.save()
  ctx.beginPath()
  ctx.rect(0, 0, W, H * 0.24)
  ctx.rect(0, H * 0.76, W, H * 0.24)
  ctx.clip()
  ctx.strokeStyle = mixRgba(pal.a, pal.base, 0.5, 0.09)
  ctx.lineWidth = W / 900
  ctx.beginPath()
  for (let i = -Math.ceil(H / (W / 192)); i <= 192; i++) {
    const x = i * (W / 192)
    ctx.moveTo(x, 0)
    ctx.lineTo(x + H, H)
  }
  ctx.stroke()
  ctx.restore()

  const C = 112
  const g = W / C
  const R = Math.round(H / g)
  const gy = H / R
  const occ = new Uint8Array(C * R)
  const at = (c: number, r: number): number => occ[(((c % C) + C) % C) + r * C] ?? 0
  const mark = (c: number, r: number, v: number) => {
    occ[(((c % C) + C) % C) + r * C] = v
  }
  const X = (c: number) => (c + 0.5) * g
  const Y = (r: number) => (r + 0.5) * gy

  const calm = (c: number, r: number) => {
    const dx = Math.abs((((c + 0.5) * g - W / 2 + W * 1.5) % W) - W / 2) / W
    const y = (r + 0.5) / R
    return dx < 0.17 && y > 0.3 && y < 0.7
  }
  const dens = (r: number) => {
    const d = Math.abs((r + 0.5) / R - 0.5) * 2
    return 0.12 + 0.88 * d * d
  }

  const chips: Chip[] = []
  const tryChip = (c0: number, r0: number, cw: number, ch: number) => {
    if (r0 < 1 || r0 + ch >= R - 1) return false
    for (let c = c0 - 1; c <= c0 + cw; c++)
      for (let r = r0 - 1; r <= r0 + ch; r++) if (at(c, r) || calm(c, r)) return false
    for (let c = c0 - 1; c <= c0 + cw; c++) for (let r = r0 - 1; r <= r0 + ch; r++) mark(c, r, 2)
    chips.push([c0, r0, cw, ch])
    return true
  }
  for (let n = 0, t = 0; n < 9 && t < 200; t++) {
    const top = n % 2 === 0
    const cw = 4 + Math.floor(rnd() * 6)
    const ch = 3 + Math.floor(rnd() * 4)
    const r0 = top ? 2 + Math.floor(rnd() * R * 0.18) : R - ch - 2 - Math.floor(rnd() * R * 0.18)
    if (tryChip(Math.floor(rnd() * C), r0, cw, ch)) n++
  }

  const traces: Trace[] = []
  for (let b = 0, t = 0; b < 7 && t < 80; t++) {
    const n = 3 + Math.floor(rnd() * 4)
    const top = b % 2 === 0
    const r0 = top ? 1 + Math.floor(rnd() * R * 0.2) : R - n - 1 - Math.floor(rnd() * R * 0.2)
    const dir = r0 < R / 2 ? 1 : -1
    const c0 = Math.floor(rnd() * C)
    const L = 16 + Math.floor(rnd() * 26)
    const L1 = 4 + Math.floor(rnd() * (L - 12))
    const d = 2 + Math.floor(rnd() * 4)
    const lines: Cell[][] = []
    let ok = true
    for (let i = 0; i < n && ok; i++) {
      const turn = dir > 0 ? L1 + i : L1 - i + n
      const cells: Cell[] = []
      let c = c0
      let r = r0 + i
      for (let s2 = 0; s2 < L; s2++) {
        cells.push([c, r])
        if (s2 >= turn && s2 < turn + d) r -= dir
        c++
      }
      for (const [cc, rr] of cells) if (rr < 0 || rr >= R || at(cc, rr) || calm(cc, rr)) ok = false
      lines.push(cells)
    }
    if (!ok) continue
    const kind = 0.5 + rnd() * 0.36
    for (const cells of lines) {
      for (const [cc, rr] of cells) mark(cc, rr, 1)
      const pts = cells.filter(
        (q, i) =>
          i === 0 || i === cells.length - 1 || q[1] - (cells[i - 1]?.[1] ?? 0) !== (cells[i + 1]?.[1] ?? 0) - q[1],
      )
      traces.push({ pts, kind, end: 1 })
    }
    b++
  }

  const starts: [number, number, number, number][] = []
  for (const [c0, r0, cw, ch] of chips) {
    for (let c = c0; c < c0 + cw; c++) {
      if (rnd() < 0.8) starts.push([c, r0 - 1, 0, -1])
      if (rnd() < 0.8) starts.push([c, r0 + ch, 0, 1])
    }
    for (let r = r0; r < r0 + ch; r++) {
      if (rnd() < 0.7) starts.push([c0 - 1, r, -1, 0])
      if (rnd() < 0.7) starts.push([c0 + cw, r, 1, 0])
    }
  }
  for (let i = 0; i < 2600; i++) {
    const c = Math.floor(rnd() * C)
    const r = Math.floor(rnd() * R)
    if (rnd() > dens(r) * (calm(c, r) ? 0.15 : 1)) continue
    const [ddx = 0, ddy = 0] = DIRS[Math.floor(rnd() * (rnd() < 0.7 ? 4 : 8))] ?? []
    starts.push([c, r, ddx, ddy])
  }

  for (const [sc, sr, sdx, sdy] of starts) {
    if (sr < 0 || sr >= R) continue
    if (at(sc, sr) === 1 || at(sc, sr) === 2) continue
    if (calm(sc, sr) && rnd() > 0.1) continue
    let c = sc
    let r = sr
    let dx = sdx
    let dy = sdy
    const pts: Cell[] = [[c, r]]
    mark(c, r, 1)
    let len = 0
    let seg = 0
    const max = 6 + Math.floor(rnd() * 34)
    while (len < max) {
      if (seg > 2 && rnd() < 0.18) {
        const turn = rnd() < 0.5 ? 1 : -1
        const a = Math.atan2(dy, dx) + (turn * Math.PI) / 4
        dx = Math.round(Math.cos(a))
        dy = Math.round(Math.sin(a))
        seg = 0
        pts.push([c, r])
      }
      const nc = c + dx
      const nr = r + dy
      if (nr < 0 || nr >= R || at(nc, nr)) break
      if (dx && dy && at(c + dx, r) === 1 && at(c, r + dy) === 1) break
      if (calm(nc, nr) && rnd() < 0.5) break
      c = nc
      r = nr
      mark(c, r, 1)
      len++
      seg++
    }
    pts.push([c, r])
    if (len < 2) continue
    let kind = rnd()
    if (kind > 0.86 && len < 9) kind = 0.6
    traces.push({ pts, kind, end: rnd() })
  }

  const each = (fn: (t: Trace, off: number) => void) => {
    for (const t of traces) {
      let minX = Infinity
      let maxX = -Infinity
      for (const [c] of t.pts) {
        minX = Math.min(minX, X(c))
        maxX = Math.max(maxX, X(c))
      }
      for (const off of [-W, 0, W]) if (maxX + off > -g * 2 && minX + off < W + g * 2) fn(t, off)
    }
  }
  const path = (t: Trace, off: number) => {
    ctx.beginPath()
    t.pts.forEach(([c, r], i) => (i ? ctx.lineTo(X(c) + off, Y(r)) : ctx.moveTo(X(c) + off, Y(r))))
  }
  ctx.lineCap = "round"
  ctx.lineJoin = "round"

  ctx.strokeStyle = mixRgba(pal.b, pal.base, 0.2, 0.9)
  ctx.lineWidth = g * 0.95
  each((t, off) => {
    path(t, off)
    ctx.stroke()
  })

  each((t, off) => {
    const glow = t.kind > 0.86
    path(t, off)
    if (glow) {
      ctx.strokeStyle = mixRgba(pal.c, pal.a, 0.3, 0.07)
      for (const w of [3.2, 2.2, 1.4, 0.9]) {
        ctx.lineWidth = g * w
        ctx.stroke()
      }
    }
    ctx.strokeStyle = glow ? pal.c : t.kind > 0.45 ? mixRgba(pal.a, pal.b, 0.35) : mixRgba(pal.a, pal.b, 0.62)
    ctx.lineWidth = glow ? g * 0.34 : g * (t.kind > 0.2 ? 0.3 : 0.5)
    ctx.stroke()
  })

  each((t, off) => {
    const glow = t.kind > 0.86
    const col = glow ? pal.c : t.kind > 0.45 ? mixRgba(pal.a, pal.b, 0.3) : mixRgba(pal.a, pal.b, 0.55)
    const ends = [t.pts[0], t.pts[t.pts.length - 1]]
    ends.forEach((end, i) => {
      if (!end) return
      const [c, r] = end
      if (at(c - 1, r) === 2 || at(c + 1, r) === 2 || at(c, r - 1) === 2 || at(c, r + 1) === 2) if (i === 0) return
      const x = X(c) + off
      const y = Y(r)
      const big = t.end > 0.5
      ctx.fillStyle = col
      ctx.beginPath()
      ctx.arc(x, y, g * (big ? 0.52 : 0.36), 0, TAU)
      ctx.fill()
      ctx.fillStyle = mixRgba(pal.base, "#000000", 0.4)
      ctx.beginPath()
      ctx.arc(x, y, g * (big ? 0.22 : 0.14), 0, TAU)
      ctx.fill()
    })
  })

  for (const [c0, r0, cw, ch] of chips) {
    for (const off of [-W, 0, W]) {
      const x = c0 * g + off
      const y = r0 * gy
      const w = cw * g
      const h = ch * gy
      if (x + w < -g * 2 || x > W + g * 2) continue
      ctx.fillStyle = mixRgba(pal.a, "#ffffff", 0.45)
      for (let c = 0; c < cw; c++) {
        ctx.fillRect(x + (c + 0.3) * g, y - gy * 0.55, g * 0.4, gy * 0.7)
        ctx.fillRect(x + (c + 0.3) * g, y + h - gy * 0.15, g * 0.4, gy * 0.7)
      }
      for (let r = 0; r < ch; r++) {
        ctx.fillRect(x - g * 0.55, y + (r + 0.3) * gy, g * 0.7, gy * 0.4)
        ctx.fillRect(x + w - g * 0.15, y + (r + 0.3) * gy, g * 0.7, gy * 0.4)
      }
      ctx.fillStyle = "rgba(0,0,0,0.45)"
      ctx.beginPath()
      ctx.roundRect(x + g * 0.15, y + gy * 0.3, w, h, g * 0.3)
      ctx.fill()
      const cg = ctx.createLinearGradient(x, y, x + w * 0.4, y + h)
      cg.addColorStop(0, mixRgba(pal.b, "#ffffff", 0.08))
      cg.addColorStop(1, mixRgba(pal.base, "#000000", 0.55))
      ctx.fillStyle = cg
      ctx.beginPath()
      ctx.roundRect(x, y, w, h, g * 0.3)
      ctx.fill()
      ctx.strokeStyle = mixRgba(pal.a, pal.b, 0.5, 0.6)
      ctx.lineWidth = g * 0.08
      ctx.stroke()
      ctx.fillStyle = mixRgba(pal.a, pal.b, 0.6, 0.6)
      ctx.beginPath()
      ctx.arc(x + g * 0.7, y + gy * 0.7, g * 0.22, 0, TAU)
      ctx.fill()
      if (w > g * 6 && h > gy * 4) {
        ctx.strokeStyle = mixRgba(pal.c, pal.b, 0.4, 0.35)
        ctx.lineWidth = g * 0.06
        ctx.strokeRect(x + w * 0.3, y + h * 0.3, w * 0.4, h * 0.4)
      }
    }
  }

  ctx.fillStyle = mixRgba(pal.c, "#ffffff", 0.2, 0.9)
  for (let i = 0; i < 160; i++) {
    const c = Math.floor(rnd() * C)
    const r = Math.floor(rnd() * R)
    if (at(c, r) || calm(c, r) || rnd() > dens(r)) continue
    mark(c, r, 1)
    const x = X(c)
    const y = Y(r)
    ctx.fillStyle = mixRgba(pal.a, pal.b, 0.4)
    ctx.beginPath()
    ctx.arc(x, y, g * 0.3, 0, TAU)
    ctx.fill()
    ctx.fillStyle = mixRgba(pal.base, "#000000", 0.4)
    ctx.beginPath()
    ctx.arc(x, y, g * 0.12, 0, TAU)
    ctx.fill()
  }

  const v = ctx.createLinearGradient(0, 0, 0, H)
  v.addColorStop(0, mixRgba(pal.base, "#000000", 0.5, 0.35))
  v.addColorStop(0.12, mixRgba(pal.base, "#000000", 0.5, 0))
  v.addColorStop(0.88, mixRgba(pal.base, "#000000", 0.5, 0))
  v.addColorStop(1, mixRgba(pal.base, "#000000", 0.5, 0.35))
  ctx.fillStyle = v
  ctx.fillRect(0, 0, W, H)
}
