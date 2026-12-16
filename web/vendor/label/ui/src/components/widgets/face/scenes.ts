import type { FaceSceneName } from "./schema"
import { box, circle, draw, icon, rect, round, text, type FaceNode, type FaceRole, type FaceShape } from "./nodes"
import { measure } from "./text"

export interface SceneFrame {
  w: number
  h: number
  size: "s" | "m" | "l"
  top: number
  foot: number
}

const dome = (x: number, y: number, r: number) =>
  `M${round(x - r)} ${round(y)}A${round(r)} ${round(r)} 0 0 1 ${round(x + r)} ${round(y)}Z`

const scatter = (n: number, x0: number, x1: number, y0: number, y1: number) =>
  Array.from(
    { length: n },
    (_, i) =>
      [
        x0 + ((0.31 + i * 0.7549) % 1) * (x1 - x0),
        y0 + ((0.17 + i * 0.5698) % 1) * (y1 - y0),
        (i * 0.618) % 1,
      ] as const,
  )

const puffs = [1, 1.35, 0.9, 1.2, 1.05, 1.4, 0.95]

function scallop(w: number, y: number, r: number, fill: FaceRole, shift = 0): FaceShape[] {
  const shapes: FaceShape[] = [{ d: rect(0, -2, w, y + 2, 0), fill }]
  let x = -r * 0.4 - shift
  for (let i = 0; x < w + r; i += 1) {
    const q = r * (puffs[i % puffs.length] ?? 1)
    shapes.push({ d: circle(x + q * 0.8, y, q), fill })
    x += q * 1.45
  }
  return shapes
}

interface Area {
  x0: number
  x1: number
  y0: number
  y1: number
  tall: boolean
}

type Sky = (c: SceneFrame, a: Area) => FaceShape[]

const cloudLine = (c: SceneFrame, a: Area, m: number) =>
  c.size === "s" ? Math.max(a.tall ? 122 : 96, c.top) : c.size === "m" ? c.h * m : Math.max(112, c.top - 6)
const puff = (c: SceneFrame) => (c.size === "l" ? 30 : c.size === "s" ? 16 : 22)

const sun: Sky = (c, a) => {
  const room = (a.y1 - a.y0) / 2
  const r =
    c.size === "s" ? c.w * (a.tall ? 0.38 : 0.32) : c.size === "m" ? Math.min(c.h * 0.38, 66) : Math.min(70, room / 1.3)
  const x = c.size === "s" ? c.w * 0.7 : c.size === "m" ? c.w - r * 1.1 : c.w * 0.66
  const y =
    c.size === "s" ? Math.max(a.y0 + r * 1.3, c.h - r * 0.7) : c.size === "m" ? c.h * 0.55 : (a.y0 + a.y1) / 2 + 6
  return [
    { d: circle(x, y, r * 2), fill: "haze" },
    { d: circle(x, y, r * 1.58), fill: "panel" },
    { d: circle(x, y, r * 1.26), fill: "mid" },
    { d: circle(x, y, r), fill: "art-sun" },
  ]
}

const heat: Sky = (c, a) => {
  const x = c.size === "m" ? c.w * 0.76 : c.w / 2
  const y = c.size === "l" ? a.y1 + 14 : c.h + (c.size === "s" ? 12 : 22)
  const r = c.size === "m" ? Math.min(c.h * 0.92, c.w * 0.3) : y - a.y0 + 4
  return [1, 0.8, 0.6, 0.4].map((f, i) => ({
    d: dome(x, y, r * f),
    fill: (["panel", "mid", "art-heat", "art-glow"] as const)[i] ?? "panel",
  }))
}

const cloud: Sky = (c, a) => {
  const y = cloudLine(c, a, 0.6) + (c.size === "l" ? 14 : 4)
  const r = puff(c) + 2
  return [
    ...scallop(c.w, y + r * 1.1, r * 1.1, "mid", 22),
    ...scallop(c.w, y + r * 0.35, r, "panel", 8),
    ...scallop(c.w, y - r * 0.4, r * 0.85, "cloud"),
  ]
}

const falls = [0.5, 0.9, 0.65, 1, 0.75, 0.45, 0.85, 0.6, 0.95, 0.7, 0.4, 0.8, 0.55, 0.35, 0.6]

const rain: Sky = (c, a) => {
  const y = cloudLine(c, a, 0.56)
  const r = puff(c)
  const n = c.size === "s" ? 7 : 15
  const foot = c.size === "l" ? a.y1 : c.h
  const top = y + r + 10
  const room = foot - top - 8
  const shapes: FaceShape[] = []
  if (room > 8)
    for (let i = 0; i < n; i += 1) {
      const x = ((i + 0.5) / n) * c.w
      const l = room * (falls[i % falls.length] ?? 0.5)
      const at = top + (room - l) * ((i * 0.37) % 1)
      shapes.push({
        d: `M${round(x + l * 0.1)} ${round(at)}L${round(x - l * 0.1)} ${round(at + l)}`,
        stroke: i % 3 ? "art-drop" : "art-foam",
        width: c.size === "l" ? 6 : 5,
      })
    }
  return [...shapes, ...scallop(c.w, y, r, "cloud")]
}

const storm: Sky = (c, a) => {
  const y = cloudLine(c, a, 0.5)
  const x = c.size === "m" ? c.w * 0.76 : c.w * 0.64
  const foot = c.size === "l" ? a.y1 + 12 : c.h + 8
  const u = Math.max(3, (foot - y) / 10)
  return [
    {
      d: `M${round(x + u * 1.6)} ${round(y)}L${round(x - u * 2.2)} ${round(y + u * 5.6)}H${round(x + u * 0.2)}L${round(x - u * 1.5)} ${round(foot)}L${round(x + u * 3.4)} ${round(y + u * 4.2)}H${round(x + u)}L${round(x + u * 4)} ${round(y)}Z`,
      fill: "art-bolt",
      stroke: "art-bolt",
      width: 4,
    },
    ...scallop(c.w, y, puff(c), "cloud"),
  ]
}

const snow: Sky = (c, a) => {
  const foot = c.size === "l" ? a.y1 : c.h
  const height = c.size === "s" ? (a.tall ? 62 : 34) : c.size === "m" ? c.h * 0.3 : 44
  const y = foot - height
  const flakes = scatter(
    c.size === "s" ? (a.tall ? 9 : 4) : c.size === "m" ? 15 : 20,
    c.size === "m" ? c.w * 0.5 : 14,
    c.w - 12,
    c.size === "m" ? 12 : a.y0 + 4,
    Math.max(a.y0 + 8, y - 2),
  )
  return [
    { d: flakes.map(([x, v, q]) => circle(x, v, 2.5 + q * 4.5)).join(""), fill: "art-snow" },
    {
      d: `M0 ${round(y + height * 0.45)}C${round(c.w * 0.22)} ${round(y + height * 0.1)} ${round(c.w * 0.38)} ${round(y + height * 0.7)} ${round(c.w * 0.58)} ${round(y + height * 0.34)}S${round(c.w * 0.86)} ${round(y - height * 0.12)} ${round(c.w)} ${round(y + height * 0.22)}V${round(foot + 2)}H0Z`,
      fill: "art-snow",
    },
  ]
}

const banks = [
  [0.3, 1.1],
  [0.06, 0.68],
  [0.42, 1.1],
  [0.14, 0.88],
  [0.02, 0.6],
  [0.5, 1.1],
  [0.2, 0.78],
] as const

const fog: Sky = (c, a) => {
  const t = c.size === "l" ? 15 : 12
  const gap = t * 0.7
  const n = Math.max(2, Math.floor((a.y1 - a.y0 - (c.size === "m" ? 24 : 4) + gap) / (t + gap)))
  const y0 = c.size === "m" ? (c.h - n * (t + gap) + gap) / 2 : a.y0 + 2
  const w = a.x1 - a.x0
  return Array.from({ length: n }, (_, i) => {
    const [p, q] = banks[i % banks.length] ?? [0, 1]
    return { d: rect(a.x0 + p * w, y0 + i * (t + gap), (q - p) * w, t, t / 2), fill: i % 2 ? "mid" : "art-foam" }
  })
}

const wind: Sky = (c, a) => {
  const x0 = c.size === "m" ? a.x0 + 8 : -6
  const h = a.y1 - a.y0
  const t = c.size === "l" ? 12 : c.size === "s" && !a.tall ? 7 : 9
  const w = a.x1 - x0
  return (
    [
      [0.28, 0.72, "mid"],
      [0.56, 0.86, "art-foam"],
      [0.84, 0.56, "mid"],
    ] as const
  ).map(([f, reach, stroke]) => {
    const y = a.y0 + h * f
    const r = Math.min(h * 0.13, 20)
    const x = x0 + w * reach - r
    return {
      d: `M${round(x0)} ${round(y)}H${round(x)}A${round(r)} ${round(r)} 0 1 0 ${round(x - r)} ${round(y - r)}`,
      stroke,
      width: t,
    }
  })
}

const night: Sky = (c, a) => {
  const room = (a.y1 - a.y0) / 2
  const r =
    c.size === "s" ? c.w * (a.tall ? 0.32 : 0.26) : c.size === "m" ? Math.min(c.h * 0.36, 70) : Math.min(66, room)
  const x = c.size === "s" ? c.w * 0.72 : c.size === "m" ? c.w - r * 1.4 : c.w * 0.7
  const y = c.size === "s" ? Math.max(a.y0 + r, c.h - r * 0.86) : c.size === "m" ? c.h * 0.52 : (a.y0 + a.y1) / 2
  const stars = scatter(c.size === "s" ? 9 : 24, a.x0 + 6, c.w - 12, a.y0 + 8, a.y1 - 10)
    .filter(([u, v]) => Math.hypot(u - x, v - y) > r + 8)
    .map(([u, v, q]) => circle(u, v, 1.2 + q * 2))
  return [
    { d: stars.join(""), fill: "ink" },
    { d: circle(x, y, r), fill: "accent" },
    { d: circle(x - r * 0.46, y - r * 0.2, r * 0.9), fill: "base" },
  ]
}

const carton: Sky = (c) => {
  const y = c.h / 2
  const t = c.size === "s" ? 30 : 36
  const step = t / 5
  let edge = `M${round(c.w - 26)} ${round(y - t / 2)}`
  for (let i = 0; i < 5; i += 1) edge += `l5 ${round(step / 2)}l-5 ${round(step / 2)}`
  return [
    { d: rect(0, y - 0.75, c.w, 1.5, 0), fill: "art-seam" },
    { d: `${edge}H0V${round(y - t / 2)}Z`, fill: "art-tape" },
  ]
}

const skies: Record<FaceSceneName, Sky> = { sun, heat, cloud, rain, storm, snow, fog, wind, night, box: carton }

export function sceneNodes(name: FaceSceneName, c: SceneFrame): FaceNode[] {
  const tall = c.size === "s" && c.h > 200
  const area: Area =
    c.size === "m"
      ? { x0: c.w * 0.5, x1: c.w, y0: 0, y1: c.h, tall }
      : { x0: 0, x1: c.w, y0: c.top, y1: c.size === "l" ? c.h - c.foot : c.h, tall }
  return [draw(0, 0, c.w, c.h, skies[name](c, area))]
}

const stickerPad = 12

export function stickerNodes(x: number, y: number, w: number, h: number): FaceNode[] {
  return [box(x, y, w, h, 9, "art-sticker")]
}

export const stickerInks = { ink: "art-sticker-ink", soft: "art-sticker-soft", pad: stickerPad } as const

export function stampNodes(value: string, right: number, y: number, room: number): FaceNode[] {
  const type = { size: 18, line: 24, weight: 700 as const, track: 1 }
  const w = Math.min(room, Math.ceil(measure(value, type)) + 24)
  const x = right - w
  return [
    { kind: "box", x, y, w, h: 32, r: 7, fill: "art-sticker", border: "art-stamp" },
    text(value, "title", "art-stamp", x + 8, y + 4, w - 16, { type, align: "center", ground: "art-sticker" }),
  ]
}

export const cartonPrints = (w: number, y: number): FaceNode[] =>
  (["arrow-up", "umbrella", "wine"] as const).map((name, i) => icon(name, w - 18 - 76 + i * 28, y, 20, "art-seam"))
