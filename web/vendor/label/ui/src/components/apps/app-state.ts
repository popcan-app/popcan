import { appPaints, cardPaint } from "@popcan/tokens/app-paint"
import type { CSSProperties } from "react"
import { appColor, isPaint, paintInk, type AppColor } from "../launcher/tint"

export const appStates = ["needs-you", "you", "agent", "next", "installing", "ready", "off"] as const

export type AppState = (typeof appStates)[number]

export const appStateLabels: Record<AppState, string> = {
  "needs-you": "Needs you",
  you: "You are using it",
  agent: "Agent is working",
  next: "Up next",
  installing: "Installing",
  ready: "Ready",
  off: "Turned off",
}

export const appGroups = ["needs-you", "in-use", "next", "installing", "ready", "off"] as const

export type AppGroupId = (typeof appGroups)[number]

export const appGroupLabels: Record<AppGroupId, string> = {
  "needs-you": "Needs you",
  "in-use": "In use now",
  next: "Up next",
  installing: "Installing",
  ready: "Ready",
  off: "Turned off",
}

export interface AppGroup<App> {
  id: AppGroupId
  apps: App[]
}

const groupOf: Record<AppState, AppGroupId> = {
  "needs-you": "needs-you",
  you: "in-use",
  agent: "in-use",
  next: "next",
  installing: "installing",
  ready: "ready",
  off: "off",
}

export function groupApps<App extends { state: AppState }>(apps: readonly App[]): AppGroup<App>[] {
  const byState = appStates.flatMap((state) => apps.filter((app) => app.state === state))
  return appGroups
    .map((id) => ({ id, apps: byState.filter((app) => groupOf[app.state] === id) }))
    .filter((group) => group.apps.length > 0)
}

export interface AppLook {
  name: string
  iconSrc?: string
  color?: AppColor
  paint?: string
}

export interface AppSurface {
  className: string
  style: CSSProperties
}

export function appSurface({ name, color, paint }: AppLook): AppSurface {
  const base = color ? appPaints[color] : isPaint(paint) ? paint : appPaints[appColor(name)]
  const ink = paintInk(base)
  const { ground, panel } = cardPaint(base, ink)
  return {
    className: ink === "dark" ? "bg-(--app-ground) text-app-ink-dark" : "bg-(--app-ground) text-app-ink",
    style: { "--app-ground": ground, "--app-panel": panel } as CSSProperties,
  }
}

export function percentOf(progress: number | null | undefined): number | null {
  if (progress === null || progress === undefined || !Number.isFinite(progress)) return null
  return Math.round(Math.min(1, Math.max(0, progress)) * 100)
}
