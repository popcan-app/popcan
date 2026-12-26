import { Progress, StatusDot } from "@popcan/ui"
import { Check, Circle } from "lucide-react"
import type { ReactNode } from "react"
import { t } from "../../i18n"
import { bytes } from "../../lib/format"

export interface Phase {
  label: string
  /** The steps of the server that it stands for */
  steps: readonly string[]
  /** What goes over during it is counted */
  counts?: boolean
}

export interface Work {
  step: string
  steps: readonly string[]
  bytes: number
  total: number
}

/** How far something long is, in a few phases of plain words. Children stand below them. */
export function Phases({ phases, work, children }: { phases: readonly Phase[]; work: Work; children?: ReactNode }) {
  const shown = phases.filter((p) => p.steps.some((s) => work.steps.includes(s)))
  const now = shown.findIndex((p) => p.steps.includes(work.step))
  return (
    <section aria-label={t("machines.progress.steps")} className="grid min-w-0 gap-4">
      <ol className="grid gap-3">
        {shown.map(({ label, counts }, at) => (
          <li key={label} aria-current={at === now ? "step" : undefined} className="grid min-w-0 gap-1.5 text-sm">
            <span className={at > now ? "flex items-center gap-3 text-muted-foreground" : "flex items-center gap-3"}>
              <span aria-hidden className="grid size-4 shrink-0 place-items-center [&_svg]:size-4">
                {at < now ? (
                  <Check />
                ) : at === now ? (
                  <StatusDot status="busy" label={null} />
                ) : (
                  <Circle className="opacity-40" />
                )}
              </span>
              <span className="min-w-0 [overflow-wrap:anywhere]">{label}</span>
              {at <= now && (
                <span className="sr-only">{t(at < now ? "machines.progress.done" : "machines.progress.now")}</span>
              )}
            </span>
            {counts && at === now && work.total > 0 && (
              <span className="ms-7 grid gap-1">
                <Progress value={Math.min(work.bytes, work.total)} max={work.total} label={label} />
                <span className="text-xs text-muted-foreground tabular-nums">
                  {t("machines.progress.size", { done: bytes(work.bytes), total: bytes(work.total) })}
                </span>
              </span>
            )}
          </li>
        ))}
      </ol>
      {children}
    </section>
  )
}
