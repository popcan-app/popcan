import { Callout, ExitTag, findExit, LoadError, type RouteExit } from "@popcan/ui"
import { Globe, Info, Lock, Route, Server, TriangleAlert, X } from "lucide-react"
import type { ReactNode } from "react"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { errText } from "./errors"
import type { ExitChoice } from "./exits-model"

const icons: Record<ExitChoice["kind"], ReactNode> = {
  direct: <Globe />,
  vpn: <Lock />,
  machine: <Server />,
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

export function Failed({ error, onRetry }: { error: unknown; onRetry: () => void }) {
  return <LoadError {...kitProps.loadError} title={errText(error)} onRetry={onRetry} />
}

export const heading = "px-1 text-2xs font-semibold text-muted-foreground"
