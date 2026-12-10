import type { Status } from "../status-dot"

export type DeviceState = "asleep" | "waking" | "online" | "sleeping" | "failed"

export type DeviceKind = "phone" | "tablet"

export type DeviceOrientation = "portrait" | "landscape"

export const deviceStateLabels: Record<DeviceState, string> = {
  asleep: "Asleep",
  waking: "Waking up",
  online: "Online",
  sleeping: "Going to sleep",
  failed: "Failed",
}

const dots: Record<DeviceState, Status> = {
  asleep: "off",
  waking: "ok",
  online: "ok",
  sleeping: "off",
  failed: "error",
}

export function deviceStateDot(state: DeviceState): Status {
  return dots[state]
}

export function isTransition(state: DeviceState): boolean {
  return state === "waking" || state === "sleeping"
}

const portraitRatio: Record<DeviceKind, number> = { phone: 9 / 19.5, tablet: 3 / 4 }

const minRatio = 0.2
const maxRatio = 5

export interface FrameRatioInput {
  kind: DeviceKind
  orientation?: DeviceOrientation
  aspectRatio?: number
}

export function frameRatio({
  kind,
  orientation = kind === "tablet" ? "landscape" : "portrait",
  aspectRatio,
}: FrameRatioInput): number {
  if (aspectRatio !== undefined && Number.isFinite(aspectRatio) && aspectRatio > 0) {
    return Math.min(maxRatio, Math.max(minRatio, aspectRatio))
  }
  const portrait = portraitRatio[kind]
  return orientation === "landscape" ? 1 / portrait : portrait
}

const bezelRem = 1.25
const maxFrameRem: Record<DeviceKind, number> = { phone: 18.75, tablet: 28.75 }

export function screenWidth(kind: DeviceKind, ratio: number): string {
  return `min(100cqw - ${bezelRem}rem, ${maxFrameRem[kind] - bezelRem}rem, (100cqh - ${bezelRem}rem) * ${ratio.toFixed(6)})`
}

const maxNameLength = 80

export function agentName(name: string | undefined): string {
  if (!name) return ""
  let out = ""
  let count = 0
  for (const char of name) {
    const code = char.codePointAt(0) ?? 0
    const control = code < 0x20 || (code >= 0x7f && code < 0xa0)
    const bidi =
      (code >= 0x202a && code <= 0x202e) ||
      (code >= 0x2066 && code <= 0x2069) ||
      code === 0x200e ||
      code === 0x200f ||
      code === 0x061c ||
      code === 0x2028 ||
      code === 0x2029
    if (control || bidi) continue
    if (count >= maxNameLength) return `${out.trim()}…`
    out += char
    count += 1
  }
  return out.trim()
}

export type StageDriver = "agent" | "you"

export interface BadgeText {
  you: string
  agent: (agent: string, activity: string) => string
}

export function badgeText(driver: StageDriver, agent: string, activity: string, text: BadgeText): string {
  return driver === "you" ? text.you : text.agent(agent, activity)
}
