import { cn } from "@popcan/ui"
import { t } from "../../i18n"
import type { Call } from "../../lib/call-wire"
import type { PhoneSnapshot } from "../../lib/phone"

export function captionsOf(snapshot: PhoneSnapshot, call: Pick<Call, "id">) {
  return {
    lines: snapshot.captions.filter((c) => c.call === call.id),
    words: snapshot.words?.call === call.id ? snapshot.words.text : undefined,
    problem: snapshot.captionProblem?.call === call.id ? snapshot.captionProblem.code : undefined,
  }
}

/** What a model heard the other side say. */
export function Captions({ call, snapshot }: { call: Call; snapshot: PhoneSnapshot }) {
  const { lines, words, problem } = captionsOf(snapshot, call)
  if (problem)
    return (
      <p role="status" className="px-1 text-sm text-pretty text-muted-foreground">
        {problem === "consent"
          ? t("callsp.dock.captions.consent")
          : problem === "unset"
            ? t("callsp.dock.captions.unset")
            : t("callcard.captions.stopped")}
      </p>
    )
  if (!lines.length && !words && !call.held) return null
  return (
    <div
      role="log"
      aria-label={t("callcard.captions.label")}
      tabIndex={0}
      className="flex max-h-40 min-w-0 animate-fade-in flex-col-reverse gap-1.5 overflow-y-auto rounded-md px-1 text-base text-pretty [overflow-wrap:anywhere] [scrollbar-width:thin]"
    >
      <div className="grid min-w-0 gap-1.5">
        {lines.map(({ id, text }, at) => (
          <p key={id} dir="auto" className={cn((words || at < lines.length - 1) && "text-muted-foreground")}>
            {text}
          </p>
        ))}
        {words && (
          <p dir="auto" aria-hidden>
            {words}
          </p>
        )}
        {call.held && <p className="text-sm text-muted-foreground">{t("callcard.captions.held")}</p>}
      </div>
    </div>
  )
}
