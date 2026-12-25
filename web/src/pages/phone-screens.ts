import type { PhoneScreenItem } from "@popcan/ui"
import type { AppAsk, AppRow, AppUse, DeviceDisplay, Snapshot } from "../api/api.gen"
import { t } from "../i18n"
import { chatPath } from "./agent-model"
import { appPath, workTitle } from "./apps-model"
import { lookOf } from "./apps/look"

export interface PhoneScreen {
  display: number
  item: PhoneScreenItem
  asks: readonly AppAsk[]
  /** Where the work on it is told and can be stopped */
  href?: string
}

export function displayName(d: Pick<DeviceDisplay, "id" | "name">): string {
  if (d.id === 0) return t("devices.display.main")
  return d.name || t("devices.display.popcan", { id: d.id })
}

export function workHref(use: AppUse, app: string): string {
  if (use.chat) return chatPath(use.chat)
  if (use.task) return `/tasks/${encodeURIComponent(use.task)}`
  return appPath(app)
}

type Apps = readonly AppRow[]
type Lease = Snapshot["leases"][number]

const works = (l: Lease) => l.holder.kind !== "owner" && !l.revoked && !l.lost

const rank = (a: AppRow) => (a.asks.length > 0 ? 0 : 4) + (a.use?.paused ? 2 : 0) + (a.use?.kind === "owner" ? 1 : 0)

/** What stands on a display: what waits for the owner first, then what works, then what the owner paused. */
function onDisplay(apps: Apps, display: number): AppRow | undefined {
  return apps.filter((a) => a.use?.display === display).toSorted((a, b) => rank(a) - rank(b))[0]
}

/** The owner's own screen first, then every other one on the phone, with the work on it. */
export function phoneScreens(
  apps: Apps,
  displays: readonly DeviceDisplay[],
  slots: Snapshot | undefined,
  icons: boolean,
): PhoneScreen[] {
  const leases = (slots?.leases ?? []).filter(works)
  const ids = new Set([
    ...displays.map((d) => d.id),
    ...apps.flatMap((a) => (a.use ? [a.use.display] : [])),
    ...leases.map((l) => l.display),
  ])
  ids.delete(0)
  return [0, ...[...ids].toSorted((a, b) => a - b)].map((display) => {
    const row = onDisplay(apps, display)
    const use = row?.use && row.use.kind !== "owner" ? row.use : undefined
    const lease = leases.find((l) => l.display === display)
    const look = row && lookOf(row, icons)
    const worked = use !== undefined || lease !== undefined
    const asks = row?.asks ?? []
    const paused = use ? use.paused : lease?.paused
    const name = displayName(displays.find((d) => d.id === display) ?? { id: display })
    const work = use ? workTitle(use) : lease?.holder.name || undefined
    return {
      display,
      asks,
      href: use && row ? workHref(use, row.app) : undefined,
      item: {
        id: String(display),
        title: display === 0 ? t("apps.phone.screens.own") : (work ?? name),
        app: look?.name ?? t("apps.phone.title"),
        iconSrc: look?.iconSrc,
        paint: look?.paint,
        state: asks.length > 0 ? "needs-you" : !worked ? "own" : paused ? "paused" : "working",
      },
    }
  })
}

/** The asked screen counts until the phone says it is not there, so that no tap meant for it lands on another one. */
export function chosenScreen(
  screens: readonly PhoneScreen[],
  asked: number | undefined,
  answered: boolean,
): { display: number; gone: boolean } {
  if (asked === undefined) return { display: 0, gone: false }
  const gone = answered && !screens.some((s) => s.display === asked)
  return { display: gone ? 0 : asked, gone }
}
