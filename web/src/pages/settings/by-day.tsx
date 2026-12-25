import type { ReactNode } from "react"
import { t } from "../../i18n"
import { dayOf, shortDate } from "../../lib/format"

/** What a list of moments says above each day. */
export function dayTitle(unixSeconds: number, nowMs: number): string {
  const day = dayOf(unixSeconds, nowMs)
  return day === "earlier" ? shortDate(unixSeconds) : t(`settings.day.${day}`)
}

/** The entries of each day together, in the order they came. */
export function groupDays<T>(list: readonly T[], at: (item: T) => number, nowMs: number): [day: string, items: T[]][] {
  const days = new Map<string, T[]>()
  for (const item of list) {
    const day = dayTitle(at(item), nowMs)
    const same = days.get(day)
    if (same) same.push(item)
    else days.set(day, [item])
  }
  return [...days]
}

export function ByDay<T>({
  list,
  at,
  now,
  children,
}: {
  list: readonly T[]
  at: (item: T) => number
  now: number
  children: (item: T) => ReactNode
}) {
  return groupDays(list, at, now).map(([day, items]) => (
    <section key={day} className="grid min-w-0 gap-3 pt-3">
      <h3 className="text-sm font-medium text-muted-foreground">{day}</h3>
      <ol className="grid min-w-0 divide-y divide-border border-y border-border text-sm">{items.map(children)}</ol>
    </section>
  ))
}
