import { applyLook, defaultLook, findLook, type LookId } from "@popcan/tokens/looks"

const KEY = "popcan.look"

export function resolveLook(setting: string | undefined, dark: boolean): LookId {
  if (setting && setting !== "system" && findLook(setting)) return setting as LookId
  return dark ? defaultLook.dark : defaultLook.light
}

function prefersDark(): boolean {
  return window.matchMedia("(prefers-color-scheme: dark)").matches
}

export function storedLook(): string | undefined {
  try {
    return localStorage.getItem(KEY) ?? undefined
  } catch {
    return undefined
  }
}

export function syncLook(setting: string | undefined): void {
  if (setting === undefined) return
  const id = resolveLook(setting, prefersDark())
  if (document.documentElement.getAttribute("data-look") !== id) applyLook(document.documentElement, id)
  if (storedLook() !== setting) {
    try {
      localStorage.setItem(KEY, setting)
    } catch {
      // storage is off; the look still applies for this page
    }
  }
}

export function applyInitialLook(): void {
  applyLook(document.documentElement, resolveLook(storedLook(), prefersDark()))
}

/** The look the light and dark switch goes to from the one that is shown. */
export function otherLook(): LookId {
  const shown = findLook(document.documentElement.getAttribute("data-look") ?? "")
  return shown?.scheme === "dark" ? defaultLook.light : defaultLook.dark
}
