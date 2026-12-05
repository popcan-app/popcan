import type { TargetAndTransition, Transition } from "motion/react"
import { duration, ease, spring } from "./tokens"

export type PresencePreset = "fade" | "pop" | "slide"

export interface PresenceMotion {
  initial: TargetAndTransition
  animate: TargetAndTransition
  exit: TargetAndTransition
}

const enterEase: [number, number, number, number] = [...ease.enter]
const exitEase: [number, number, number, number] = [...ease.exit]

export const enterFade: Transition = { duration: duration.base, ease: enterEase }
export const exitFade: Transition = { duration: duration.fast, ease: exitEase }
export const instant: Transition = { duration: 0 }

const hidden: Record<PresencePreset, TargetAndTransition> = {
  fade: { opacity: 0, scale: 0.985 },
  pop: { opacity: 0, scale: 0.96 },
  slide: { opacity: 0, y: 8 },
}

const shown: Record<PresencePreset, TargetAndTransition> = {
  fade: { opacity: 1, scale: 1 },
  pop: { opacity: 1, scale: 1 },
  slide: { opacity: 1, y: 0 },
}

export function presenceMotion(preset: PresencePreset, reduced: boolean): PresenceMotion {
  if (reduced) {
    return {
      initial: { opacity: 0 },
      animate: { opacity: 1, transition: enterFade },
      exit: { opacity: 0, transition: exitFade },
    }
  }
  return {
    initial: hidden[preset],
    animate: { ...shown[preset], transition: { ...spring.enter, opacity: enterFade } },
    exit: { ...hidden[preset], transition: exitFade },
  }
}

export interface CollapseMotion {
  animate: TargetAndTransition
  transition: Transition
}

export const collapsed: TargetAndTransition = { height: 0, opacity: 0 }
export const expanded: TargetAndTransition = { height: "auto", opacity: 1 }

export function collapseMotion(open: boolean, reduced: boolean): CollapseMotion {
  if (reduced) return { animate: open ? expanded : collapsed, transition: instant }
  if (open) return { animate: expanded, transition: { ...spring.ui, opacity: enterFade } }
  return { animate: collapsed, transition: { ...exitFade, opacity: { duration: duration.instant, ease: exitEase } } }
}

export interface TickFormat {
  decimals?: number
  group?: string
}

const MAX_DECIMALS = 6
const MAX_GROUP = 4

export function clampDecimals(decimals: number | undefined): number {
  if (decimals === undefined || !Number.isFinite(decimals)) return 0
  return Math.min(MAX_DECIMALS, Math.max(0, Math.trunc(decimals)))
}

export function groupDigits(digits: string, separator: string): string {
  if (!separator || digits.length <= 3) return digits
  const head = digits.length % 3 || 3
  let out = digits.slice(0, head)
  for (let index = head; index < digits.length; index += 3) out += separator + digits.slice(index, index + 3)
  return out
}

export function formatTick(value: number, { decimals, group = "" }: TickFormat = {}): string {
  if (!Number.isFinite(value)) return "—"
  const fixed = value.toFixed(clampDecimals(decimals))
  if (fixed.includes("e")) return fixed
  const negative = fixed.startsWith("-") && Number(fixed) !== 0
  const unsigned = fixed.replace(/^-/, "")
  const dot = unsigned.indexOf(".")
  const whole = dot === -1 ? unsigned : unsigned.slice(0, dot)
  const fraction = dot === -1 ? "" : unsigned.slice(dot)
  return `${negative ? "-" : ""}${groupDigits(whole, group.slice(0, MAX_GROUP))}${fraction}`
}
