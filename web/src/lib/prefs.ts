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
      return "/devices"
    case "inbox":
      return "/inbox"
    case "last":
      return lastPage && lastPage.startsWith("/") && !lastPage.startsWith("//") && lastPage !== "/" ? lastPage : null
    default:
      return null
  }
}

export function applyPrefs(root: HTMLElement, prefs: Prefs | undefined): void {
  if (!prefs) return
  root.style.setProperty("--blur-glass", glassBlur(prefs))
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
