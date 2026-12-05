import { Check, Clock, X } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { isoTime } from "../activity/activity-format"
import { displayText, formatClock } from "./inbox-format"

export type AnsweredOutcome = "allowed" | "denied" | "answered" | "expired"

const outcomes = {
  allowed: { icon: Check, tone: "bg-ok-soft text-ok" },
  denied: { icon: X, tone: "bg-danger-soft text-danger" },
  answered: { icon: Check, tone: "bg-ok-soft text-ok" },
  expired: { icon: Clock, tone: "bg-muted text-muted-foreground" },
} as const

export interface AnsweredBannerLabels {
  verb: (outcome: AnsweredOutcome) => string
}

export const answeredBannerLabels: AnsweredBannerLabels = {
  verb: (outcome) =>
    outcome === "allowed"
      ? "allowed"
      : outcome === "denied"
        ? "denied"
        : outcome === "answered"
          ? "answered"
          : "expired",
}

export interface AnsweredBannerProps extends Omit<ComponentProps<"div">, "children"> {
  outcome: AnsweredOutcome
  who?: string
  answer?: string
  verb?: string
  at?: number
  timeZone?: string
  locale?: string
  detail?: ReactNode
}

function AnsweredBanner({
  outcome,
  who,
  answer,
  verb,
  at,
  timeZone,
  locale,
  detail,
  className,
  ...props
}: AnsweredBannerProps) {
  const { icon: Icon, tone } = outcomes[outcome]
  const time = at === undefined ? "" : formatClock(at, { timeZone, locale })
  const safeWho = who ? displayText(who, 120).text : ""
  const safeAnswer = answer ? displayText(answer, 500).text : ""

  return (
    <div
      data-slot="answered-banner"
      data-outcome={outcome}
      role="status"
      className={cn("flex min-w-0 items-start gap-2 rounded-lg-plus px-3 py-2.5 text-sm font-medium", tone, className)}
      {...props}
    >
      <Icon aria-hidden className="mt-0.5 size-4 shrink-0" />
      <div className="grid min-w-0 flex-1 gap-0.5">
        <p data-slot="answered-banner-text" className="min-w-0 [overflow-wrap:anywhere]">
          {safeWho && (
            <bdi data-slot="answered-banner-who" className="font-semibold">
              {safeWho}
            </bdi>
          )}
          {safeWho && " "}
          <span>{verb ?? answeredBannerLabels.verb(outcome)}</span>
          {safeAnswer && " "}
          {safeAnswer && (
            <bdi data-slot="answered-banner-answer" className="font-semibold">
              {safeAnswer}
            </bdi>
          )}
          {time && (
            <>
              {" · "}
              <time data-slot="answered-banner-time" dateTime={isoTime(at)} className="tabular-nums">
                {time}
              </time>
            </>
          )}
        </p>
        {detail && (
          <p data-slot="answered-banner-detail" className="min-w-0 text-xs opacity-80 [overflow-wrap:anywhere]">
            {detail}
          </p>
        )}
      </div>
    </div>
  )
}

export { AnsweredBanner }
