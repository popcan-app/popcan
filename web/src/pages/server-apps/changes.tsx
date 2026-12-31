import { Checkbox } from "@popcan/ui"
import type { ReactNode } from "react"
import type { ServerAppPlan } from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { ErrorLine } from "../../lib/act"
import { changeText, needsTick, wishText } from "./model"

const WEIGHTS: Readonly<Record<string, MessageKey>> = {
  more: "serverapps.change.more",
  risk: "serverapps.change.risk",
}

export function Changes({ changes, children }: Pick<ServerAppPlan, "changes"> & { children?: ReactNode }) {
  return (
    <section aria-label={t("serverapps.review.changes")} className="grid min-w-0 gap-2">
      <h2 className="text-title font-medium">{t("serverapps.review.changes")}</h2>
      {children}
      {changes.length === 0 && !children && (
        <p className="text-sm text-muted-foreground">{t("serverapps.review.noChanges")}</p>
      )}
      {changes.length > 0 && (
        <ul className="grid gap-2 text-sm">
          {changes.map((c) => (
            <li key={`${c.what}:${c.service}:${c.subject}`} className="[overflow-wrap:anywhere]">
              {changeText(c)}
              {c.weight !== "same" && (
                <span className={needsTick(c) ? "ms-2 text-warn" : "ms-2 text-muted-foreground"}>
                  {t(WEIGHTS[c.weight] ?? "serverapps.change.less")}
                </span>
              )}
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

/** What an app may do beyond its own folders, with the one tick for it. */
export function Wishes({
  wishes,
  label,
  tick,
  agreed,
  missed,
  onAgreed,
}: Pick<ServerAppPlan, "wishes"> & {
  /** Without it nothing has to be agreed to */
  label?: string
  tick: string
  agreed: boolean
  missed: boolean
  onAgreed: (on: boolean) => void
}) {
  if (wishes.length === 0 && !label) return null
  return (
    <section aria-label={t("serverapps.review.wishes")} className="grid min-w-0 gap-3 border-s-2 border-warn ps-4">
      {wishes.length > 0 && (
        <>
          <h2 className="text-title font-medium">{t("serverapps.review.wishes")}</h2>
          <p className="text-sm text-muted-foreground">{t("serverapps.review.wishesHint")}</p>
          <ul className="grid list-disc gap-1.5 ps-5 text-sm">
            {wishes.map((w) => (
              <li key={`${w.code}:${w.service}:${w.subject}`} className="[overflow-wrap:anywhere]">
                {wishText(w)}
              </li>
            ))}
          </ul>
        </>
      )}
      {label && (
        <>
          <label htmlFor={tick} className="flex min-h-8 items-center gap-2.5 text-sm font-medium max-md:min-h-11">
            <Checkbox
              id={tick}
              checked={agreed}
              aria-invalid={missed && !agreed}
              onCheckedChange={(on) => onAgreed(on === true)}
            />
            {label}
          </label>
          <ErrorLine text={missed && !agreed ? t("serverapps.review.allowFirst") : undefined} />
        </>
      )}
    </section>
  )
}
