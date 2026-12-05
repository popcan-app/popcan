export type Pt = readonly [number, number]

export const TAB_ICON_VIEWBOX = 24
export const TAB_ICON_MIN = 1
export const TAB_ICON_MAX = 23
export const TAB_ICON_LIMITS = {
  bytes: 2048,
  numberLength: 24,
  commands: 256,
  points: 512,
  perimeter: 400,
  minArea: 1,
  magnitude: 1000,
  minRadius: 0.001,
} as const

export type TabIconProblem =
  | "not-text"
  | "empty"
  | "too-long"
  | "bad-character"
  | "bad-command"
  | "bad-number"
  | "missing-arguments"
  | "not-closed"
  | "several-shapes"
  | "too-complex"
  | "out-of-bounds"
  | "degenerate"

export type TabIconResult = { ok: true; d: string } | { ok: false; reason: TabIconProblem }

export interface PathTrace {
  points: Pt[]
  extremes: Pt[]
  problem: TabIconProblem | null
  closed: boolean
  commands: number
}

const ARITY: Record<string, number> = { M: 2, L: 2, H: 1, V: 1, C: 6, S: 4, Q: 4, T: 2, A: 7, Z: 0 }

const isDigit = (c: number) => c >= 48 && c <= 57
const isSpace = (c: number) => c === 32 || c === 9 || c === 10 || c === 13 || c === 12
const COMMANDS = "MmLlHhVvCcSsQqTtAaZz"

const isCommand = (ch: string) => ch.length === 1 && COMMANDS.includes(ch)
const isNumberStart = (c: number) => isDigit(c) || c === 43 || c === 45 || c === 46
const isAllowed = (c: number) =>
  isDigit(c) ||
  isSpace(c) ||
  c === 43 ||
  c === 44 ||
  c === 45 ||
  c === 46 ||
  c === 69 ||
  c === 101 ||
  isCommand(String.fromCharCode(c))

const ang = (ux: number, uy: number, vx: number, vy: number) => Math.atan2(ux * vy - uy * vx, ux * vx + uy * vy)

const inside = (t: number) => t > 0 && t < 1

const cubicAt = (p0: number, p1: number, p2: number, p3: number, t: number) => {
  const u = 1 - t
  return u * u * u * p0 + 3 * u * u * t * p1 + 3 * u * t * t * p2 + t * t * t * p3
}

const quadAt = (p0: number, p1: number, p2: number, t: number) => {
  const u = 1 - t
  return u * u * p0 + 2 * u * t * p1 + t * t * p2
}

function quadRoot(p0: number, p1: number, p2: number): number | null {
  const den = p0 - 2 * p1 + p2
  if (den === 0) return null
  const t = (p0 - p1) / den
  return inside(t) ? t : null
}

function cubicRoots(p0: number, p1: number, p2: number, p3: number): number[] {
  const a = -p0 + 3 * p1 - 3 * p2 + p3
  const b = 2 * (p0 - 2 * p1 + p2)
  const c = p1 - p0
  if (Math.abs(a) < 1e-12) return b === 0 ? [] : [-c / b].filter(inside)
  const disc = b * b - 4 * a * c
  if (disc < 0) return []
  const sq = Math.sqrt(disc)
  return [(-b + sq) / (2 * a), (-b - sq) / (2 * a)].filter(inside)
}

export function tracePath(d: unknown, seg = 10): PathTrace {
  const out: Pt[] = []
  const extremes: Pt[] = []
  const finite = (p: Pt) => p.every(Number.isFinite)
  const trace = (problem: TabIconProblem | null, closed = false, commands = 0): PathTrace => {
    const f = out[0]
    const l = out[out.length - 1]
    if (out.length > 1 && f && l && Math.hypot(f[0] - l[0], f[1] - l[1]) < 1e-6) out.pop()
    const broken = problem === null && !(out.every(finite) && extremes.every(finite))
    return {
      points: out.filter(finite),
      extremes: extremes.filter(finite),
      problem: broken ? "bad-number" : problem,
      closed,
      commands,
    }
  }
  if (typeof d !== "string") return trace("not-text")
  if (d.length > TAB_ICON_LIMITS.bytes) return trace("too-long")
  for (let k = 0; k < d.length; k++) if (!isAllowed(d.charCodeAt(k))) return trace("bad-character")
  const n = d.length
  let pos = 0
  let x = 0
  let y = 0
  let sx = 0
  let sy = 0
  let cx = 0
  let cy = 0
  let last = ""

  const skipSpace = () => {
    while (pos < n && isSpace(d.charCodeAt(pos))) pos++
  }
  const skipSeparator = () => {
    skipSpace()
    if (d.charCodeAt(pos) === 44) {
      pos++
      skipSpace()
    }
  }
  const missing = (): TabIconProblem => (pos >= n || isCommand(d.charAt(pos)) ? "missing-arguments" : "bad-number")
  const readNumber = (): number | TabIconProblem => {
    skipSeparator()
    const start = pos
    if (pos < n && (d.charCodeAt(pos) === 43 || d.charCodeAt(pos) === 45)) pos++
    let digits = 0
    while (pos < n && isDigit(d.charCodeAt(pos))) {
      pos++
      digits++
    }
    if (pos < n && d.charCodeAt(pos) === 46) {
      pos++
      while (pos < n && isDigit(d.charCodeAt(pos))) {
        pos++
        digits++
      }
    }
    if (digits === 0) {
      pos = start
      return missing()
    }
    if (pos < n && (d.charCodeAt(pos) === 101 || d.charCodeAt(pos) === 69)) {
      pos++
      if (pos < n && (d.charCodeAt(pos) === 43 || d.charCodeAt(pos) === 45)) pos++
      let exp = 0
      while (pos < n && isDigit(d.charCodeAt(pos))) {
        pos++
        exp++
      }
      if (exp === 0) return "bad-number"
    }
    if (pos - start > TAB_ICON_LIMITS.numberLength) return "bad-number"
    const value = Number(d.slice(start, pos))
    return Number.isFinite(value) && Math.abs(value) <= TAB_ICON_LIMITS.magnitude ? value : "bad-number"
  }
  const readFlag = (): number | TabIconProblem => {
    skipSeparator()
    const c = d.charCodeAt(pos)
    if (c === 48 || c === 49) {
      pos++
      return c - 48
    }
    return missing()
  }

  const cubic = (x1: number, y1: number, x2: number, y2: number, ex: number, ey: number) => {
    for (const t of cubicRoots(x, x1, x2, ex).concat(cubicRoots(y, y1, y2, ey)))
      extremes.push([cubicAt(x, x1, x2, ex, t), cubicAt(y, y1, y2, ey, t)])
    for (let k = 1; k <= seg; k++) {
      const t = k / seg
      const u = 1 - t
      out.push([
        u * u * u * x + 3 * u * u * t * x1 + 3 * u * t * t * x2 + t * t * t * ex,
        u * u * u * y + 3 * u * u * t * y1 + 3 * u * t * t * y2 + t * t * t * ey,
      ])
    }
    cx = x2
    cy = y2
    x = ex
    y = ey
  }
  const quad = (x1: number, y1: number, ex: number, ey: number) => {
    for (const t of [quadRoot(x, x1, ex), quadRoot(y, y1, ey)])
      if (t !== null) extremes.push([quadAt(x, x1, ex, t), quadAt(y, y1, ey, t)])
    for (let k = 1; k <= seg; k++) {
      const t = k / seg
      const u = 1 - t
      out.push([u * u * x + 2 * u * t * x1 + t * t * ex, u * u * y + 2 * u * t * y1 + t * t * ey])
    }
    cx = x1
    cy = y1
    x = ex
    y = ey
  }
  const arc = (rx0: number, ry0: number, rot: number, fa: number, fs: number, ex: number, ey: number) => {
    let rx = Math.abs(rx0)
    let ry = Math.abs(ry0)
    if (rx === 0 || ry === 0 || (x === ex && y === ey)) {
      x = ex
      y = ey
      out.push([x, y])
      return
    }
    const ph = (rot * Math.PI) / 180
    const cp = Math.cos(ph)
    const sp = Math.sin(ph)
    const dx = (x - ex) / 2
    const dy = (y - ey) / 2
    const x1 = cp * dx + sp * dy
    const y1 = -sp * dx + cp * dy
    const lam = (x1 * x1) / (rx * rx) + (y1 * y1) / (ry * ry)
    if (lam > 1) {
      rx *= Math.sqrt(lam)
      ry *= Math.sqrt(lam)
    }
    const den = rx * rx * y1 * y1 + ry * ry * x1 * x1
    let co = Math.sqrt(Math.max(0, (rx * rx * ry * ry - den) / (den || 1)))
    if (fa === fs) co = -co
    const cxp = (co * rx * y1) / ry
    const cyp = (-co * ry * x1) / rx
    const ccx = cp * cxp - sp * cyp + (x + ex) / 2
    const ccy = sp * cxp + cp * cyp + (y + ey) / 2
    const ux = (x1 - cxp) / rx
    const uy = (y1 - cyp) / ry
    const t1 = ang(1, 0, ux, uy)
    let dt = ang(ux, uy, (-x1 - cxp) / rx, (-y1 - cyp) / ry)
    if (!fs && dt > 0) dt -= Math.PI * 2
    else if (fs && dt < 0) dt += Math.PI * 2
    const steps = Math.max(4, Math.ceil(Math.abs(dt) / (Math.PI / 12)))
    for (let k = 1; k <= steps; k++) {
      const t = t1 + (dt * k) / steps
      out.push([
        ccx + rx * Math.cos(t) * cp - ry * Math.sin(t) * sp,
        ccy + rx * Math.cos(t) * sp + ry * Math.sin(t) * cp,
      ])
    }
    x = ex
    y = ey
  }

  let cmd = ""
  let commands = 0
  skipSpace()
  if (pos >= n) return trace("empty")
  while (pos < n) {
    const ch = d.charAt(pos)
    if (isCommand(ch)) {
      cmd = ch
      pos++
    } else if (!cmd || cmd.toUpperCase() === "Z" || !isNumberStart(d.charCodeAt(pos))) {
      return trace("bad-command", false, commands)
    }
    const C = cmd.toUpperCase()
    if (commands === 0 && C !== "M") return trace("bad-command", false, commands)
    if (++commands > TAB_ICON_LIMITS.commands) return trace("too-complex", false, commands)
    if (C === "Z") {
      x = sx
      y = sy
      cx = x
      cy = y
      last = C
      skipSpace()
      if (pos < n) return trace(isCommand(d.charAt(pos)) ? "several-shapes" : "bad-command", true, commands)
      return trace(null, true, commands)
    }
    const args: number[] = []
    const arity = ARITY[C] ?? 0
    for (let k = 0; k < arity; k++) {
      const v = C === "A" && (k === 3 || k === 4) ? readFlag() : readNumber()
      if (typeof v === "string") return trace(v, false, commands)
      if (C === "A" && k < 2 && v !== 0 && Math.abs(v) < TAB_ICON_LIMITS.minRadius)
        return trace("bad-number", false, commands)
      args.push(v)
    }
    const rel = cmd !== C
    const ox = rel ? x : 0
    const oy = rel ? y : 0
    const a = (k: number) => args[k] ?? 0
    if (C === "M") {
      if (commands > 1) return trace("several-shapes", false, commands)
      x = ox + a(0)
      y = oy + a(1)
      sx = x
      sy = y
      out.push([x, y])
      cmd = rel ? "l" : "L"
    } else if (C === "L") {
      x = ox + a(0)
      y = oy + a(1)
      out.push([x, y])
    } else if (C === "H") {
      x = ox + a(0)
      out.push([x, y])
    } else if (C === "V") {
      y = oy + a(0)
      out.push([x, y])
    } else if (C === "C") {
      cubic(ox + a(0), oy + a(1), ox + a(2), oy + a(3), ox + a(4), oy + a(5))
    } else if (C === "S") {
      const smooth = last === "C" || last === "S"
      cubic(smooth ? 2 * x - cx : x, smooth ? 2 * y - cy : y, ox + a(0), oy + a(1), ox + a(2), oy + a(3))
    } else if (C === "Q") {
      quad(ox + a(0), oy + a(1), ox + a(2), oy + a(3))
    } else if (C === "T") {
      const smooth = last === "Q" || last === "T"
      quad(smooth ? 2 * x - cx : x, smooth ? 2 * y - cy : y, ox + a(0), oy + a(1))
    } else {
      arc(a(0), a(1), a(2), a(3), a(4), ox + a(5), oy + a(6))
    }
    if (C !== "C" && C !== "S" && C !== "Q" && C !== "T") {
      cx = x
      cy = y
    }
    last = C
    if (out.length > TAB_ICON_LIMITS.points) return trace("too-complex", false, commands)
    skipSeparator()
  }
  return trace("not-closed", false, commands)
}

export function pathPoints(d: string, seg = 10): Pt[] {
  return tracePath(d, seg).points
}

function perimeter(pts: readonly Pt[]): number {
  let sum = 0
  for (let i = 0; i < pts.length; i++) {
    const a = pts[i]
    const b = pts[(i + 1) % pts.length]
    if (a && b) sum += Math.hypot(b[0] - a[0], b[1] - a[1])
  }
  return sum
}

function area(pts: readonly Pt[]): number {
  let sum = 0
  for (let i = 0; i < pts.length; i++) {
    const a = pts[i]
    const b = pts[(i + 1) % pts.length]
    if (a && b) sum += a[0] * b[1] - b[0] * a[1]
  }
  return Math.abs(sum) / 2
}

export function tabIconOutline(d: unknown): { points: Pt[]; problem: TabIconProblem | null } {
  const t = tracePath(d)
  if (t.problem) return { points: [], problem: t.problem }
  const pts = t.points
  const outside = ([px, py]: Pt) => px < TAB_ICON_MIN || px > TAB_ICON_MAX || py < TAB_ICON_MIN || py > TAB_ICON_MAX
  if (pts.some(outside) || t.extremes.some(outside)) return { points: [], problem: "out-of-bounds" }
  if (perimeter(pts) > TAB_ICON_LIMITS.perimeter) return { points: [], problem: "too-complex" }
  if (pts.length < 3 || area(pts) < TAB_ICON_LIMITS.minArea) return { points: [], problem: "degenerate" }
  return { points: pts, problem: null }
}

export function validateTabIcon(d: unknown): TabIconResult {
  const { problem } = tabIconOutline(d)
  return problem === null && typeof d === "string" ? { ok: true, d } : { ok: false, reason: problem ?? "not-text" }
}
