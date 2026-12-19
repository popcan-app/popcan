import type { Alert } from "../api/api.gen"
import { reduceMotion, type Prefs } from "./prefs"

export interface Shown {
  id: string
  kind: Alert["kind"]
  app?: string
  title?: string
  phone: boolean
}

export function visualAlertsOn(prefs: Prefs | undefined): boolean {
  return prefs?.["a11y.visualAlerts"] === "true"
}

/** The alerts not shown yet, oldest first; seen remembers them. The first look only learns what is there. */
export function freshAlerts(alerts: readonly Alert[] | undefined, seen: Set<string>, first: boolean): Shown[] {
  const out: Shown[] = []
  for (const a of alerts ?? []) {
    const id = `phone:${a.id}`
    if (seen.has(id)) continue
    seen.add(id)
    if (!first) out.push({ id, kind: a.kind, app: a.app, title: a.title, phone: true })
  }
  return out
}

/** Whether the flash keeps still: the panel's setting first, the system's when it says to follow it. */
export function stillFlash(prefs: Prefs | undefined, systemReduces: boolean): boolean {
  const r = reduceMotion(prefs)
  return r === "on" || (r === "system" && systemReduces)
}

export const VIBRATION = [300, 150, 300, 150, 300] as const
