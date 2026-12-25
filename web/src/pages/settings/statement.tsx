import { useMemo } from "react"
import { t } from "../../i18n"
import { useHead } from "./head"

const LIMITS = [
  "tree",
  "olderImage",
  "visible",
  "voice",
  "captions",
  "gestures",
  "motion",
  "columns",
  "tested",
] as const

export function Statement() {
  useHead(useMemo(() => ({ description: t("settings.accessibility.statement.intro") }), []))
  return (
    <dl className="grid min-w-0 divide-y divide-border border-y border-border">
      {LIMITS.map((l) => (
        <div
          key={l}
          className="grid min-w-0 grid-cols-[11rem_minmax(0,1fr)] gap-x-6 gap-y-1 py-3.5 text-sm max-md:grid-cols-1"
        >
          <dt className="font-medium">{t(`settings.accessibility.statement.name.${l}`)}</dt>
          <dd className="text-muted-foreground">{t(`settings.accessibility.statement.limit.${l}`)}</dd>
        </div>
      ))}
    </dl>
  )
}
