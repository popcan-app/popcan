import type { Call } from "../../lib/call-wire"

/** Minutes and seconds until a wait ends, or nothing once it has. */
export function timeLeft(until: number, now: number): string | undefined {
  const s = Math.ceil((until - now) / 1000)
  if (s <= 0) return undefined
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`
}

/** Whether the server takes this as a code somebody heard: 3 to 12 letters and digits. */
export function goodCode(typed: string): boolean {
  return /^[0-9A-Za-z]{3,12}$/.test(typed.replaceAll(/[ -]/g, ""))
}

export function hearable(calls: readonly Call[], wait: string): Call | undefined {
  return calls.find((c) => c.wait === wait && c.state !== "ended" && c.may.includes("listen"))
}
