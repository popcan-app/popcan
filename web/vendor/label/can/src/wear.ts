import { mix, rgba } from "./color"
import { hashText, seeded, type Random } from "./random"

export const SERIAL_MIN = 1
export const SERIAL_MAX = 99999
export const WEAR_MAX = 0.38

export type WearTier = "factory-new" | "minimal-wear" | "field-tested"

export const WEAR_TIERS: readonly { id: WearTier; name: string; below: number }[] = [
  { id: "factory-new", name: "Factory New", below: 0.07 },
  { id: "minimal-wear", name: "Minimal Wear", below: 0.15 },
  { id: "field-tested", name: "Field-Tested", below: WEAR_MAX },
]

export interface Scratch {
  u: number
  v: number
  length: number
  angle: number
  bend: number
  width: number
  alpha: number
}

export interface Chip {
  u: number
  v: number
  size: number
  points: readonly (readonly [number, number])[]
}

export interface Rub {
  u: number
  v: number
  rx: number
  ry: number
  alpha: number
}

export interface Dent {
  u: number
  v: number
  sigmaU: number
  sigmaV: number
  depth: number
}

export interface LidScratch {
  r: number
  a: number
  length: number
  angle: number
  width: number
  alpha: number
}

export interface WearPlan {
  serial: number
  float: number
  tier: WearTier
  scratches: readonly Scratch[]
  chips: readonly Chip[]
  rubs: readonly Rub[]
  dents: readonly Dent[]
  lidScratches: readonly LidScratch[]
}

export function clampSerial(value: number): number {
  if (!Number.isFinite(value)) return SERIAL_MIN
  return Math.min(SERIAL_MAX, Math.max(SERIAL_MIN, Math.trunc(value)))
}

export function serialDraft(text: string): { text: string; serial: number | null } {
  const digits = text.replace(/\D/g, "").slice(0, 5)
  return { text: digits, serial: digits ? clampSerial(Number.parseInt(digits, 10)) : null }
}

export function parseSerial(text: string): number | null {
  const digits = text.replace(/\D/g, "").slice(0, 5)
  if (!digits) return null
  return clampSerial(Number.parseInt(digits, 10))
}

export function nextSerial(serial: number): number {
  const s = clampSerial(serial)
  const next = (hashText(`can-${s}`) % SERIAL_MAX) + SERIAL_MIN
  return next === s ? (s % SERIAL_MAX) + SERIAL_MIN : next
}

export function formatSerial(serial: number): string {
  return `No. ${String(clampSerial(serial)).padStart(5, "0")}`
}

export function tierOf(float: number): WearTier {
  for (const tier of WEAR_TIERS) if (float < tier.below) return tier.id
  return "field-tested"
}

export function tierName(tier: WearTier): string {
  return WEAR_TIERS.find((t) => t.id === tier)?.name ?? "Field-Tested"
}

export function wearFloat(serial: number): number {
  const rnd = seeded(`wear-${clampSerial(serial)}`)
  const f = WEAR_MAX * Math.pow(rnd(), 1.7)
  return Math.min(WEAR_MAX - 1e-6, f)
}

const range = (rnd: Random, lo: number, hi: number) => lo + (hi - lo) * rnd()

function makeScratches(rnd: Random, f: number): Scratch[] {
  const fresh = f < 0.07
  const n = Math.round(1 + (fresh ? f * 60 : 4 + f * 70))
  return Array.from({ length: n }, () => {
    const cluster = rnd() < 0.55
    const flat = rnd() < 0.6
    return {
      u: rnd(),
      v: cluster ? range(rnd, 0.62, 0.95) : range(rnd, 0.06, 0.95),
      length: fresh ? range(rnd, 0.004, 0.02) : range(rnd, 0.006, 0.05 + f * 0.08),
      angle: flat ? range(rnd, -0.35, 0.35) : range(rnd, -Math.PI / 2, Math.PI / 2),
      bend: range(rnd, -0.25, 0.25),
      width: fresh ? range(rnd, 0.35, 0.8) : range(rnd, 0.5, 1.6 + f * 3),
      alpha: fresh ? range(rnd, 0.25, 0.5) : range(rnd, 0.45, 0.9),
    }
  })
}

function makeChips(rnd: Random, f: number): Chip[] {
  const n = f < 0.07 ? 0 : Math.round(f * 90)
  return Array.from({ length: n }, () => {
    const top = rnd() < 0.45
    const corners = 5 + Math.floor(rnd() * 4)
    const points = Array.from({ length: corners }, (_, i) => {
      const a = (i / corners) * Math.PI * 2
      const r = range(rnd, 0.45, 1)
      return [Math.cos(a) * r, Math.sin(a) * r] as const
    })
    return {
      u: rnd(),
      v: top ? range(rnd, 0.005, 0.06) : range(rnd, 0.93, 0.995),
      size: range(rnd, 0.6, 1.4 + f * 6),
      points,
    }
  })
}

function makeRubs(rnd: Random, f: number): Rub[] {
  const n = f < 0.07 ? 0 : Math.round(1 + f * 6)
  return Array.from({ length: n }, () => ({
    u: rnd(),
    v: rnd() < 0.5 ? range(rnd, 0.2, 0.4) : range(rnd, 0.6, 0.85),
    rx: range(rnd, 0.02, 0.06),
    ry: range(rnd, 0.03, 0.1),
    alpha: range(rnd, 0.04, 0.08 + f * 0.2),
  }))
}

function makeDents(rnd: Random, f: number): Dent[] {
  let n = 0
  if (f >= 0.15) n = 1 + Math.floor(rnd() * 3)
  else if (f >= 0.07) n = rnd() < 0.6 ? 1 : 0
  return Array.from({ length: n }, () => ({
    u: rnd(),
    v: range(rnd, 0.22, 0.8),
    sigmaU: range(rnd, 0.07, 0.16),
    sigmaV: range(rnd, 0.08, 0.2),
    depth: Math.min(0.03, range(rnd, 0.006, 0.02) * (0.6 + f * 2)),
  }))
}

function makeLidScratches(rnd: Random, f: number): LidScratch[] {
  const n = Math.round(f * 26)
  return Array.from({ length: n }, () => ({
    r: range(rnd, 0.15, 0.9),
    a: rnd() * Math.PI * 2,
    length: range(rnd, 0.04, 0.12 + f * 0.3),
    angle: rnd() * Math.PI,
    width: range(rnd, 0.6, 1.6),
    alpha: range(rnd, 0.3, 0.7),
  }))
}

export function wearPlan(serial: number): WearPlan {
  const s = clampSerial(serial)
  const float = wearFloat(s)
  const rnd = seeded(`wear-plan-${s}`)
  return {
    serial: s,
    float,
    tier: tierOf(float),
    scratches: makeScratches(rnd, float),
    chips: makeChips(rnd, float),
    rubs: makeRubs(rnd, float),
    dents: makeDents(rnd, float),
    lidScratches: makeLidScratches(rnd, float),
  }
}

function wrapped(u: number, extent: number, W: number): number[] {
  const x = u * W
  const out = [x]
  if (x - extent < 0) out.push(x + W)
  if (x + extent > W) out.push(x - W)
  return out
}

function strokeScratch(ctx: CanvasRenderingContext2D, s: Scratch, x: number, y: number, W: number) {
  const half = (s.length * W) / 2
  const dx = Math.cos(s.angle) * half
  const dy = Math.sin(s.angle) * half
  const nx = -Math.sin(s.angle) * half * s.bend
  const ny = Math.cos(s.angle) * half * s.bend
  ctx.beginPath()
  ctx.moveTo(x - dx, y - dy)
  ctx.quadraticCurveTo(x + nx, y + ny, x + dx, y + dy)
  ctx.stroke()
}

export function paintPrintWear(
  ctx: CanvasRenderingContext2D,
  W: number,
  H: number,
  plan: WearPlan,
  metal: string,
): void {
  const px = W / 4096
  const shine = mix(metal, "#ffffff", 0.35)
  const shade = mix(metal, "#000000", 0.55)
  ctx.save()
  ctx.setTransform(1, 0, 0, 1, 0, 0)
  ctx.lineCap = "round"
  for (const r of plan.rubs) {
    for (const x of wrapped(r.u, r.rx * W, W)) {
      ctx.save()
      ctx.translate(x, r.v * H)
      ctx.scale(r.rx * W, r.ry * H)
      const g = ctx.createRadialGradient(0, 0, 0, 0, 0, 1)
      g.addColorStop(0, shine)
      g.addColorStop(0.6, rgba(metal, 0.6))
      g.addColorStop(1, rgba(metal, 0))
      ctx.globalAlpha = r.alpha
      ctx.fillStyle = g
      ctx.beginPath()
      ctx.arc(0, 0, 1, 0, Math.PI * 2)
      ctx.fill()
      ctx.restore()
    }
  }
  for (const s of plan.scratches) {
    const extent = s.length * W
    for (const x of wrapped(s.u, extent, W)) {
      const y = s.v * H
      ctx.globalAlpha = s.alpha * 0.35
      ctx.strokeStyle = shade
      ctx.lineWidth = (s.width + 0.8) * px * 2
      strokeScratch(ctx, s, x + px, y + px * 1.5, W)
      ctx.globalAlpha = s.alpha
      ctx.strokeStyle = shine
      ctx.lineWidth = s.width * px * 2
      strokeScratch(ctx, s, x, y, W)
    }
  }
  ctx.fillStyle = shine
  for (const c of plan.chips) {
    const size = c.size * px * 6
    for (const x of wrapped(c.u, size, W)) {
      ctx.globalAlpha = 0.85
      ctx.beginPath()
      c.points.forEach(([cx, cy], i) => {
        if (i === 0) ctx.moveTo(x + cx * size, c.v * H + cy * size)
        else ctx.lineTo(x + cx * size, c.v * H + cy * size)
      })
      ctx.closePath()
      ctx.fill()
    }
  }
  ctx.restore()
}

export function paintWearBump(
  ctx: CanvasRenderingContext2D,
  grain: HTMLCanvasElement,
  W: number,
  H: number,
  plan: WearPlan,
): void {
  const px = W / 4096
  ctx.save()
  ctx.setTransform(1, 0, 0, 1, 0, 0)
  ctx.globalAlpha = 1
  ctx.drawImage(grain, 0, 0, W, H)
  ctx.lineCap = "round"
  ctx.strokeStyle = "#000000"
  for (const s of plan.scratches) {
    for (const x of wrapped(s.u, s.length * W, W)) {
      ctx.globalAlpha = Math.min(1, s.alpha + 0.2)
      ctx.lineWidth = Math.max(1, s.width * px * 2)
      strokeScratch(ctx, s, x, s.v * H, W)
    }
  }
  ctx.restore()
}

export function paintLidWear(bump: CanvasRenderingContext2D, size: number, plan: WearPlan): void {
  const half = size / 2
  bump.save()
  bump.setTransform(1, 0, 0, 1, 0, 0)
  bump.lineCap = "round"
  bump.strokeStyle = "#000000"
  for (const s of plan.lidScratches) {
    const cx = half + Math.cos(s.a) * s.r * half
    const cy = half + Math.sin(s.a) * s.r * half
    const len = (s.length * half) / 2
    bump.globalAlpha = Math.min(1, s.alpha * 1.3)
    bump.lineWidth = s.width * (size / 2048) * 1.5
    bump.beginPath()
    bump.moveTo(cx - Math.cos(s.angle) * len, cy - Math.sin(s.angle) * len)
    bump.lineTo(cx + Math.cos(s.angle) * len, cy + Math.sin(s.angle) * len)
    bump.stroke()
  }
  bump.restore()
}

export interface DentField {
  depth: number
  du: number
  dv: number
}

export function dentAt(dents: readonly Dent[], u: number, sv: number, length: number): DentField {
  let depth = 0
  let du = 0
  let dv = 0
  for (const d of dents) {
    let delta = u - d.u
    delta -= Math.round(delta)
    const su = delta * Math.PI * 2
    const sy = sv - d.v * length
    const a = su / d.sigmaU
    const b = sy / d.sigmaV
    const rho2 = a * a + b * b
    if (rho2 > 16) continue
    const e = d.depth * Math.exp(-rho2 / 2)
    depth += e
    du += (-e * su) / (d.sigmaU * d.sigmaU)
    dv += (-e * sy) / (d.sigmaV * d.sigmaV)
  }
  return { depth, du, dv }
}
