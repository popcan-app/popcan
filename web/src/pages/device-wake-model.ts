import type { DevicePrefs } from "../api/api.gen"
import { type MessageKey, t } from "../i18n"
import { clock } from "../lib/format"

export type WakeInterval = DevicePrefs["wakeForPush"]

export const wakeIntervals: readonly { value: WakeInterval; label: MessageKey }[] = [
  { value: "off", label: "devices.wake.interval.off" },
  { value: "every15", label: "devices.wake.interval.every15" },
  { value: "every30", label: "devices.wake.interval.every30" },
  { value: "every60", label: "devices.wake.interval.every60" },
]

export const wakeMinuteChoices: readonly number[] = [1, 2, 3, 5, 10, 15, 30]

export function isWakeInterval(v: string): v is WakeInterval {
  return wakeIntervals.some((w) => w.value === v)
}

export function wakeMinuteOptions(current: number): number[] {
  const out = new Set(wakeMinuteChoices)
  if (Number.isInteger(current) && current >= 1 && current <= 30) out.add(current)
  return [...out].toSorted((a, b) => a - b)
}

export function wakeSummary(p: Pick<DevicePrefs, "mode" | "wakeForPush" | "wake">): string | undefined {
  if (p.mode === "always-on" || p.wakeForPush === "off") return undefined
  if (p.wake.active) return t("devices.wake.active")
  const parts: string[] = []
  if (p.wake.nextAt) parts.push(t("devices.wake.next", { time: clock(p.wake.nextAt) }))
  if (p.wake.lastAt) parts.push(t("devices.wake.last", { time: clock(p.wake.lastAt), count: p.wake.lastNotes }))
  return parts.length > 0 ? parts.join(" · ") : undefined
}
