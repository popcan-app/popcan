import { channels, lightness, mix, ratio, shade } from "./widget-color"

export const appPaints = {
  green: "#2f9e44",
  amber: "#f2a20c",
  blue: "#4263eb",
  yellow: "#f5d33b",
  violet: "#7048e8",
  teal: "#0b7285",
  orange: "#e8590c",
  slate: "#495057",
  pink: "#d6336c",
  red: "#c92a2a",
  sky: "#1c7ed6",
  emerald: "#087f5b",
  indigo: "#364fc7",
  purple: "#862e9c",
  gold: "#e07000",
  charcoal: "#343a40",
  brown: "#6b3e26",
} as const

export const appInks = { light: "#ffffff", dark: "#1f1803" } as const

export type AppInk = keyof typeof appInks

export interface CardPaint {
  ground: string
  panel: string
}

const readable = 4.5
const white = "#ffffff"

const passes = (hex: string, ink: AppInk) => ratio(channels(hex), channels(appInks[ink])) >= readable

function settle(hex: string, ink: AppInk): string {
  let out = hex
  for (let step = 0; step < 60 && !passes(out, ink); step += 1) {
    out = ink === "light" ? shade(out, 0.97) : mix(out, white, 0.06)
  }
  return passes(out, ink) ? out : mix(out, ink === "light" ? "#000000" : white, 1)
}

export function cardPaint(hex: string, ink: AppInk): CardPaint {
  const ground = settle(hex.toLowerCase(), ink)
  if (ink === "dark") {
    const darker = shade(ground, 0.9)
    return { ground, panel: passes(darker, ink) ? darker : mix(ground, white, 0.32) }
  }
  return { ground, panel: lightness(ground) < 0.3 ? mix(ground, white, 0.12) : shade(ground, 0.78) }
}
