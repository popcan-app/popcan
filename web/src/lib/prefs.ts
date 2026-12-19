import { applyAppearance, type ContrastMode } from "@popcan/tokens/looks"
import { setHourCycle } from "./format"

export type Prefs = Record<string, string>

export const DEFAULT_BLUR = 28
export const DEFAULT_SIDEBAR = 276
export const LAST_PAGE_KEY = "popcan.lastPage"

export const APPEARANCE_KEYS = [
  "appearance.look",
  "appearance.glass",
  "appearance.blur",
  "appearance.sidebarWidth",
] as const

function int(v: string | undefined, fallback: number, min: number, max: number): number {
  const n = Number(v)
  return v === undefined || v === "" || !Number.isInteger(n) ? fallback : Math.min(max, Math.max(min, n))
}

export function glassBlur(prefs: Prefs | undefined): string {
  if (prefs?.["appearance.glass"] === "false") return "0px"
  return `${int(prefs?.["appearance.blur"], DEFAULT_BLUR, 0, 40)}px`
}

export function sidebarWidth(prefs: Prefs | undefined): number {
  return int(prefs?.["appearance.sidebarWidth"], DEFAULT_SIDEBAR, 220, 380)
}

export function shortcutsOn(prefs: Prefs | undefined): boolean {
  return prefs?.["panel.shortcuts"] !== "false"
}

export function startPath(prefs: Prefs | undefined, lastPage: string | null): string | null {
  switch (prefs?.["panel.openOn"]) {
    case "devices":
      return "/apps"
    case "inbox":
      return "/inbox"
    case "last":
      return lastPage && lastPage.startsWith("/") && !lastPage.startsWith("//") && lastPage !== "/" ? lastPage : null
    default:
      return null
  }
}

export type Density = "compact" | "comfortable" | "large"
export type Contrast = "system" | "standard" | "more"
export type ReduceMotion = "system" | "on" | "off"
export type ReleaseKey = "ctrlBracket" | "ctrlBackquote" | "ctrlPeriod"

function pick<T extends string>(v: string | undefined, options: readonly T[], fallback: T): T {
  return options.find((o) => o === v) ?? fallback
}

export function density(prefs: Prefs | undefined): Density {
  return pick(prefs?.["a11y.density"], ["compact", "comfortable", "large"], "comfortable")
}

export function contrast(prefs: Prefs | undefined): Contrast {
  return pick(prefs?.["a11y.contrast"], ["system", "standard", "more"], "system")
}

export function reduceMotion(prefs: Prefs | undefined): ReduceMotion {
  return pick(prefs?.["a11y.reduceMotion"], ["system", "on", "off"], "system")
}

export function releaseKey(prefs: Prefs | undefined): ReleaseKey {
  return pick(prefs?.["a11y.releaseKey"], ["ctrlBracket", "ctrlBackquote", "ctrlPeriod"], "ctrlBracket")
}

export function accessibilityOn(prefs: Prefs | undefined): boolean {
  return prefs?.["a11y.mode"] === "on"
}

export type ScreenView = "video" | "text" | "both"

export function screenView(prefs: Prefs | undefined): ScreenView {
  return pick(prefs?.["a11y.view"], ["video", "text", "both"], "video")
}

export function forwardsTab(prefs: Prefs | undefined): boolean {
  return prefs?.["a11y.forwardTab"] === "true"
}

export function fullResolution(prefs: Prefs | undefined): boolean {
  return prefs?.["a11y.fullResolution"] === "true"
}

/** How long a message that hides by itself stays, in ms; Infinity keeps it until it is closed. */
export function toastDuration(prefs: Prefs | undefined): number {
  const v = pick(prefs?.["a11y.toastTimeout"], ["5", "10", "30", "never"], "10")
  return v === "never" ? Infinity : Number(v) * 1000
}

const KIT_CONTRAST: Record<Contrast, ContrastMode> = { system: "auto", standard: "normal", more: "more" }

export function applyPrefs(root: HTMLElement, prefs: Prefs | undefined): void {
  if (!prefs) return
  root.style.setProperty("--blur-glass", glassBlur(prefs))
  applyAppearance(root, { density: density(prefs), contrast: KIT_CONTRAST[contrast(prefs)] })
  root.setAttribute("data-reduce-motion", reduceMotion(prefs))
  setHourCycle(prefs["panel.timeFormat"] === "12" ? "h12" : "h23")
}

export function readLastPage(): string | null {
  try {
    return localStorage.getItem(LAST_PAGE_KEY)
  } catch {
    return null
  }
}

export function rememberPage(path: string): void {
  try {
    localStorage.setItem(LAST_PAGE_KEY, path)
  } catch {
    // storage is off; "last page" then opens the Overview
  }
}

export type VoiceMode = "pushToTalk" | "conversation"

export function voiceMode(prefs: Prefs | undefined): VoiceMode {
  return pick(prefs?.["voice.mode"], ["pushToTalk", "conversation"], "pushToTalk")
}

export function speaksReplies(prefs: Prefs | undefined): boolean {
  return prefs?.["voice.speakReplies"] === "true"
}

export function noiseSuppression(prefs: Prefs | undefined): boolean {
  return prefs?.["voice.noiseSuppression"] !== "false"
}

export function voiceKeys(prefs: Prefs | undefined): { talk: string; stop: string } {
  return { talk: prefs?.["voice.keys.talk"] ?? "Alt+Shift+V", stop: prefs?.["voice.keys.stop"] ?? "Alt+Shift+X" }
}

export function recognizesScreens(prefs: Prefs | undefined): boolean {
  return prefs?.["a11y.recognize"] === "true"
}

export function understandsRequests(prefs: Prefs | undefined): boolean {
  return prefs?.["voice.intent"] !== "false"
}
