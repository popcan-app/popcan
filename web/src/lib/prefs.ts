import { applyAppearance, type ContrastMode } from "@popcan/tokens/looks"
import type { BottomPanelTab } from "@popcan/ui"
import type { ReducedMotion } from "@popcan/ui/motion"
import { setHourCycle } from "./format"

export type Prefs = Record<string, string>

export const DEFAULT_BLUR = 28
export const DEFAULT_SIDEBAR = 264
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

export type Side = "phone" | "changes" | "skill"

export interface Arrangement {
  side: Side
  bottom: BottomPanelTab
  panelOpen: boolean
  panelHeight: number
  sideWidth: number
}

export const PANEL_HEIGHT = 208
export const SIDE_WIDTH = 304

/** How the owner arranged Develop. */
export function arrangement(prefs: Prefs | undefined): Arrangement {
  return {
    side: pick(prefs?.["develop.side"], ["phone", "changes", "skill"], "changes"),
    bottom: pick(prefs?.["develop.bottom"], ["runs", "output", "problems"], "runs"),
    panelOpen: prefs?.["develop.panelOpen"] !== "false",
    panelHeight: int(prefs?.["develop.panelHeight"], PANEL_HEIGHT, 120, 560),
    sideWidth: int(prefs?.["develop.sideWidth"], SIDE_WIDTH, 240, 560),
  }
}

export function shortcutsOn(prefs: Prefs | undefined): boolean {
  return prefs?.["panel.shortcuts"] !== "false"
}

export function startPath(prefs: Prefs | undefined, lastPage: string | null): string | null {
  switch (prefs?.["panel.openOn"]) {
    case "phone":
      return "/phone"
    case "inbox":
      return "/inbox"
    case "last":
      return lastPage && lastPage.startsWith("/") && !lastPage.startsWith("//") && lastPage !== "/" ? lastPage : null
    default:
      return null
  }
}

/** Where the panel goes when it is opened. An address that names a page or fills in a task stays. */
export function startsAt(opened: string, now: string, prefs: Prefs | undefined, lastPage: string | null) {
  return opened === "/" && now === "/" ? startPath(prefs, lastPage) : null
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

const KIT_MOTION: Record<ReduceMotion, ReducedMotion> = { system: "user", on: "always", off: "never" }

export function kitReducedMotion(prefs: Prefs | undefined): ReducedMotion {
  return KIT_MOTION[reduceMotion(prefs)]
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

const KIT_CONTRAST: Record<Contrast, ContrastMode> = { system: "auto", standard: "normal", more: "more" }

export function applyPrefs(root: HTMLElement, prefs: Prefs | undefined): void {
  if (!prefs) return
  root.style.setProperty("--blur-glass", glassBlur(prefs))
  applyAppearance(root, { density: density(prefs), contrast: KIT_CONTRAST[contrast(prefs)] })
  root.setAttribute("data-reduce-motion", reduceMotion(prefs))
  setHourCycle(prefs["panel.timeFormat"] === "12" ? "h12" : "h23")
}

function lastPageKey(mode: string | undefined): string {
  return mode ? `${LAST_PAGE_KEY}.${mode}` : LAST_PAGE_KEY
}

/** The last page, of the whole panel or of one of its modes. */
export function readLastPage(mode?: string): string | null {
  try {
    return localStorage.getItem(lastPageKey(mode))
  } catch {
    return null
  }
}

export function rememberPage(path: string, mode?: string): void {
  try {
    localStorage.setItem(lastPageKey(mode), path)
  } catch {
    // storage is off; "last page" then opens Home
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

/** The pause that ends a phrase. */
export function endOfSpeech(prefs: Prefs | undefined): number {
  return int(prefs?.["voice.endOfSpeechMs"], 700, 250, 1500)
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
