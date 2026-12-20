import { contrast } from "./contrast"
import { isWidgetColor, widgetPalettes, type WidgetPaletteName } from "./widgets"

/** HCT (hue, chroma, tone) after Material Color Utilities (Apache-2.0); see NOTICE. */
export interface Hct {
  hue: number
  chroma: number
  tone: number
}

type Vec = readonly [number, number, number]

const whiteD65: Vec = [95.047, 100, 108.883]
const toXyz = [
  [0.41233895, 0.35762064, 0.18051042],
  [0.2126, 0.7152, 0.0722],
  [0.01932141, 0.11916382, 0.95034478],
] as const
const fromXyz = [
  [3.2413774792388685, -1.5376652402851851, -0.49885366846268053],
  [-0.9691452513005321, 1.8758853451067872, 0.04156585616912061],
  [0.05562093689691305, -0.20395524564742123, 1.0571799111220335],
] as const

const dot = (row: Vec, v: Vec) => row[0] * v[0] + row[1] * v[1] + row[2] * v[2]
const clamp = (lo: number, hi: number, v: number) => Math.min(hi, Math.max(lo, v))
const radians = (deg: number) => (deg * Math.PI) / 180
const sanitize = (deg: number) => ((deg % 360) + 360) % 360

function linearized(channel: number): number {
  const v = channel / 255
  return (v <= 0.040449936 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4) * 100
}

function delinearized(linear: number): number {
  const v = linear / 100
  const out = v <= 0.0031308 ? v * 12.92 : 1.055 * v ** (1 / 2.4) - 0.055
  return clamp(0, 255, Math.round(out * 255))
}

const e = 216 / 24389
const kappa = 24389 / 27
const labF = (t: number) => (t > e ? Math.cbrt(t) : (kappa * t + 16) / 116)
const labInvf = (ft: number) => (ft ** 3 > e ? ft ** 3 : (116 * ft - 16) / kappa)
const yFromLstar = (lstar: number) => 100 * labInvf((lstar + 16) / 116)
const lstarFromY = (y: number) => labF(y / 100) * 116 - 16

type Rgb = Vec

const rgbOf = (hex: string): Rgb => [1, 3, 5].map((i) => Number.parseInt(hex.slice(i, i + 2), 16)) as unknown as Rgb
const hexOf = (rgb: Rgb) => `#${rgb.map((v) => v.toString(16).padStart(2, "0")).join("")}`
const linearOf = (rgb: Rgb): Vec => [linearized(rgb[0]), linearized(rgb[1]), linearized(rgb[2])]
const lstarOf = (rgb: Rgb) => lstarFromY(dot(toXyz[1], linearOf(rgb)))

function rgbFromXyz(xyz: Vec): Rgb {
  return [delinearized(dot(fromXyz[0], xyz)), delinearized(dot(fromXyz[1], xyz)), delinearized(dot(fromXyz[2], xyz))]
}

function grey(lstar: number): Rgb {
  const v = delinearized(yFromLstar(lstar))
  return [v, v, v]
}

const vc = (() => {
  const adapting = ((200 / Math.PI) * yFromLstar(50)) / 100
  const [x, y, z] = whiteD65
  const rW = x * 0.401288 + y * 0.650173 + z * -0.051461
  const gW = x * -0.250268 + y * 1.204414 + z * 0.045854
  const bW = x * -0.002079 + y * 0.048952 + z * 0.953127
  const f = 1
  const c = 0.69
  const d = clamp(0, 1, f * (1 - (1 / 3.6) * Math.exp((-adapting - 42) / 92)))
  const rgbD: Vec = [d * (100 / rW) + 1 - d, d * (100 / gW) + 1 - d, d * (100 / bW) + 1 - d]
  const k = 1 / (5 * adapting + 1)
  const k4 = k ** 4
  const fl = k4 * adapting + 0.1 * (1 - k4) ** 2 * Math.cbrt(5 * adapting)
  const n = yFromLstar(50) / whiteD65[1]
  const z2 = 1.48 + Math.sqrt(n)
  const nbb = 0.725 / n ** 0.2
  const factor = (w: number, i: 0 | 1 | 2) => ((fl * rgbD[i] * w) / 100) ** 0.42
  const rgbA = [factor(rW, 0), factor(gW, 1), factor(bW, 2)].map((v) => (400 * v) / (v + 27.13)) as unknown as Vec
  const aw = (2 * rgbA[0] + rgbA[1] + 0.05 * rgbA[2]) * nbb
  return { n, aw, nbb, ncb: nbb, c, nc: f, rgbD, fl, fLRoot: fl ** 0.25, z: z2 }
})()

interface Cam {
  hue: number
  chroma: number
  j: number
  jstar: number
  astar: number
  bstar: number
}

function ucs(j: number, chroma: number, hue: number): Cam {
  const m = chroma * vc.fLRoot
  const mstar = (1 / 0.0228) * Math.log1p(0.0228 * m)
  return {
    hue,
    chroma,
    j,
    jstar: ((1 + 100 * 0.007) * j) / (1 + 0.007 * j),
    astar: mstar * Math.cos(radians(hue)),
    bstar: mstar * Math.sin(radians(hue)),
  }
}

function camOf(rgb: Rgb): Cam {
  const lin = linearOf(rgb)
  const xyz: Vec = [dot(toXyz[0], lin), dot(toXyz[1], lin), dot(toXyz[2], lin)]
  const cone: Vec = [
    0.401288 * xyz[0] + 0.650173 * xyz[1] - 0.051461 * xyz[2],
    -0.250268 * xyz[0] + 1.204414 * xyz[1] + 0.045854 * xyz[2],
    -0.002079 * xyz[0] + 0.048952 * xyz[1] + 0.953127 * xyz[2],
  ]
  const [rA, gA, bA] = cone.map((v, i) => {
    const dv = (vc.rgbD[i] ?? 1) * v
    const af = ((vc.fl * Math.abs(dv)) / 100) ** 0.42
    return (Math.sign(dv) * 400 * af) / (af + 27.13)
  }) as unknown as Vec
  const a = (11 * rA - 12 * gA + bA) / 11
  const b = (rA + gA - 2 * bA) / 9
  const u = (20 * rA + 20 * gA + 21 * bA) / 20
  const p2 = (40 * rA + 20 * gA + bA) / 20
  const hue = sanitize((Math.atan2(b, a) * 180) / Math.PI)
  const j = 100 * ((p2 * vc.nbb) / vc.aw) ** (vc.c * vc.z)
  const huePrime = hue < 20.14 ? hue + 360 : hue
  const eHue = 0.25 * (Math.cos(radians(huePrime) + 2) + 3.8)
  const t = ((50000 / 13) * eHue * vc.nc * vc.ncb * Math.hypot(a, b)) / (u + 0.305)
  const alpha = t ** 0.9 * (1.64 - 0.29 ** vc.n) ** 0.73
  return ucs(j, alpha * Math.sqrt(j / 100), hue)
}

function viewed(j: number, chroma: number, hue: number): Rgb {
  const alpha = chroma === 0 || j === 0 ? 0 : chroma / Math.sqrt(j / 100)
  const t = (alpha / (1.64 - 0.29 ** vc.n) ** 0.73) ** (1 / 0.9)
  const h = radians(hue)
  const eHue = 0.25 * (Math.cos(h + 2) + 3.8)
  const ac = vc.aw * (j / 100) ** (1 / vc.c / vc.z)
  const p1 = eHue * (50000 / 13) * vc.nc * vc.ncb
  const p2 = ac / vc.nbb
  const [sin, cos] = [Math.sin(h), Math.cos(h)]
  const gamma = (23 * (p2 + 0.305) * t) / (23 * p1 + 11 * t * cos + 108 * t * sin)
  const a = gamma * cos
  const b = gamma * sin
  const back = (v: number, i: 0 | 1 | 2) => {
    const base = Math.max(0, (27.13 * Math.abs(v)) / (400 - Math.abs(v)))
    return (Math.sign(v) * (100 / vc.fl) * base ** (1 / 0.42)) / vc.rgbD[i]
  }
  const rF = back((460 * p2 + 451 * a + 288 * b) / 1403, 0)
  const gF = back((460 * p2 - 891 * a - 261 * b) / 1403, 1)
  const bF = back((460 * p2 - 220 * a - 6300 * b) / 1403, 2)
  return rgbFromXyz([
    1.86206786 * rF - 1.01125463 * gF + 0.14918677 * bF,
    0.38752654 * rF + 0.62144744 * gF - 0.00897398 * bF,
    -0.0158415 * rF - 0.03412294 * gF + 1.04996444 * bF,
  ])
}

const distance = (a: Cam, b: Cam) => 1.41 * Math.hypot(a.jstar - b.jstar, a.astar - b.astar, a.bstar - b.bstar) ** 0.63

function byJ(hue: number, chroma: number, tone: number): Rgb | undefined {
  let [low, high] = [0, 100]
  let best: { dL: number; dE: number; rgb: Rgb } | undefined
  while (Math.abs(low - high) > 0.01) {
    const mid = low + (high - low) / 2
    const rgb = viewed(mid, chroma, hue)
    const lstar = lstarOf(rgb)
    const dL = Math.abs(tone - lstar)
    if (dL < 0.2) {
      const cam = camOf(rgb)
      const dE = distance(cam, ucs(cam.j, cam.chroma, hue))
      if (dE <= 1) best = { dL, dE, rgb }
    }
    if (best && best.dL === 0 && best.dE === 0) break
    if (lstar < tone) low = mid
    else high = mid
  }
  return best?.rgb
}

function solve(hue: number, chroma: number, tone: number): Rgb {
  if (chroma < 1 || Math.round(tone) <= 0 || Math.round(tone) >= 100) return grey(tone)
  const h = sanitize(hue)
  let [low, high, mid] = [0, chroma, chroma]
  let answer: Rgb | undefined
  let first = true
  while (Math.abs(low - high) >= 0.4) {
    const found = byJ(h, mid, tone)
    if (first) {
      if (found) return found
      first = false
    } else if (found) {
      answer = found
      low = mid
    } else high = mid
    mid = low + (high - low) / 2
  }
  return answer ?? grey(tone)
}

export function hctFromHex(hex: string): Hct | undefined {
  if (!isWidgetColor(hex)) return undefined
  const rgb = rgbOf(hex.toLowerCase())
  const cam = camOf(rgb)
  return { hue: cam.hue, chroma: cam.chroma, tone: lstarOf(rgb) }
}

export function hexFromHct(hue: number, chroma: number, tone: number): string {
  const ok = [hue, chroma, tone].every(Number.isFinite)
  return hexOf(ok ? solve(hue, clamp(0, 200, chroma), clamp(0, 100, tone)) : grey(50))
}

export type TonalPalette = (tone: number) => string

export function tonalPalette(hue: number, chroma: number): TonalPalette {
  const seen = new Map<number, string>()
  return (tone) => {
    const key = Math.round(clamp(0, 100, tone))
    const hit = seen.get(key)
    if (hit) return hit
    const out = hexFromHct(hue, chroma, key)
    seen.set(key, out)
    return out
  }
}

export const m3Roles = [
  "primary",
  "onPrimary",
  "primaryContainer",
  "onPrimaryContainer",
  "secondary",
  "onSecondary",
  "secondaryContainer",
  "onSecondaryContainer",
  "tertiary",
  "onTertiary",
  "tertiaryContainer",
  "onTertiaryContainer",
  "surface",
  "onSurface",
  "surfaceVariant",
  "onSurfaceVariant",
  "inverseSurface",
  "inverseOnSurface",
  "inversePrimary",
  "outline",
] as const

export type M3Role = (typeof m3Roles)[number]
export type M3Scheme = Record<M3Role, string>

/** Each text role and the ground it sits on; every pair reads at 4.5:1 at least. A ground is settled before its text. */
export const m3Pairs = [
  ["primary", "surface"],
  ["onPrimary", "primary"],
  ["onPrimaryContainer", "primaryContainer"],
  ["onSecondary", "secondary"],
  ["onSecondaryContainer", "secondaryContainer"],
  ["onTertiary", "tertiary"],
  ["onTertiaryContainer", "tertiaryContainer"],
  ["onSurface", "surface"],
  ["onSurfaceVariant", "surface"],
  ["onSurfaceVariant", "surfaceVariant"],
  ["inverseOnSurface", "inverseSurface"],
  ["inversePrimary", "inverseSurface"],
] as const satisfies readonly (readonly [M3Role, M3Role])[]

export const m3MinContrast = 4.5

type Key = "a1" | "a2" | "a3" | "n1" | "n2"
type Tones = Record<M3Role, readonly [Key, number]>

const lightTones: Tones = {
  primary: ["a1", 40],
  onPrimary: ["a1", 100],
  primaryContainer: ["a1", 90],
  onPrimaryContainer: ["a1", 10],
  secondary: ["a2", 40],
  onSecondary: ["a2", 100],
  secondaryContainer: ["a2", 90],
  onSecondaryContainer: ["a2", 10],
  tertiary: ["a3", 40],
  onTertiary: ["a3", 100],
  tertiaryContainer: ["a3", 90],
  onTertiaryContainer: ["a3", 10],
  surface: ["n1", 98],
  onSurface: ["n1", 10],
  surfaceVariant: ["n2", 90],
  onSurfaceVariant: ["n2", 30],
  inverseSurface: ["n1", 20],
  inverseOnSurface: ["n1", 95],
  inversePrimary: ["a1", 80],
  outline: ["n2", 50],
}

const darkTones: Tones = {
  primary: ["a1", 80],
  onPrimary: ["a1", 20],
  primaryContainer: ["a1", 30],
  onPrimaryContainer: ["a1", 90],
  secondary: ["a2", 80],
  onSecondary: ["a2", 20],
  secondaryContainer: ["a2", 30],
  onSecondaryContainer: ["a2", 90],
  tertiary: ["a3", 80],
  onTertiary: ["a3", 20],
  tertiaryContainer: ["a3", 30],
  onTertiaryContainer: ["a3", 90],
  surface: ["n1", 6],
  onSurface: ["n1", 90],
  surfaceVariant: ["n2", 30],
  onSurfaceVariant: ["n2", 80],
  inverseSurface: ["n1", 90],
  inverseOnSurface: ["n1", 20],
  inversePrimary: ["a1", 40],
  outline: ["n2", 60],
}

function scheme(palettes: Record<Key, TonalPalette>, tones: Tones): M3Scheme {
  const tone = { ...tones }
  const at = (role: M3Role) => palettes[tone[role][0]](tone[role][1])
  for (const [text, ground] of m3Pairs) {
    const away = tone[ground][1] >= 50 ? -1 : 1
    for (let i = 0; i < 40 && contrast(at(text), at(ground)) < m3MinContrast; i += 1) {
      const [key, value] = tone[text]
      const next = clamp(0, 100, value + away * 2)
      if (next === value) break
      tone[text] = [key, next]
    }
  }
  return Object.fromEntries(m3Roles.map((role) => [role, at(role)])) as M3Scheme
}

export interface M3Schemes {
  light: M3Scheme
  dark: M3Scheme
}

/** Light and dark Material 3 roles from one brand colour, each text role checked against its ground. */
export function m3SchemesFrom(color: string): M3Schemes | undefined {
  const seed = hctFromHex(color)
  if (!seed) return undefined
  const palettes: Record<Key, TonalPalette> = {
    a1: tonalPalette(seed.hue, Math.max(48, seed.chroma)),
    a2: tonalPalette(seed.hue, 16),
    a3: tonalPalette(seed.hue + 60, 24),
    n1: tonalPalette(seed.hue, 4),
    n2: tonalPalette(seed.hue, 8),
  }
  return { light: scheme(palettes, lightTones), dark: scheme(palettes, darkTones) }
}

const byPalette = new Map<WidgetPaletteName, M3Schemes>()

/** The Material 3 roles a native renderer maps a widget palette to, seeded by the palette's light base. */
export function widgetPaletteM3(name: WidgetPaletteName): M3Schemes {
  const hit = byPalette.get(name)
  if (hit) return hit
  const out = m3SchemesFrom(widgetPalettes[name].light.base) as M3Schemes
  byPalette.set(name, out)
  return out
}
