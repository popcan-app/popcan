import { Callout, ExitTag, findExit, type RouteExit } from "@popcan/ui"
import { Globe, Info, Lock, Route, TriangleAlert, X } from "lucide-react"
import type { ReactNode } from "react"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import type { ExitChoice } from "./exits-model"

const icons: Record<ExitChoice["kind"], ReactNode> = {
  direct: <Globe />,
  vpn: <Lock />,
  block: <X />,
  missing: <TriangleAlert />,
  default: <Route />,
}

export function kitExits(choices: readonly ExitChoice[]): RouteExit[] {
  return choices.map((c) => ({ id: c.id, label: c.label, tone: c.tone, icon: icons[c.kind] }))
}

export function ExitBadge({ exits, id }: { exits: readonly RouteExit[]; id: string }) {
  const exit = findExit(exits, id)
  return <ExitTag label={exit.label} tone={exit.tone} icon={exit.icon} />
}

export function errText(e: unknown): string {
  if (e instanceof ApiError && e.status === 409) return t("internetp.error.stale")
  return e instanceof Error && e.message ? e.message : t("internetp.error.generic")
}

const infoIcon = <Info />
const warnIcon = <TriangleAlert />

export function UdpNote() {
  return (
    <Callout tone="info" icon={infoIcon}>
      {t("internetp.route.udpNote")}
    </Callout>
  )
}

export function ErrorNote({ text }: { text: string | undefined }) {
  if (!text) return null
  return (
    <Callout tone="danger" icon={warnIcon} role="alert">
      <span dir="auto">{text}</span>
    </Callout>
  )
}

export const heading = "px-1 text-2xs font-semibold text-muted-foreground"
