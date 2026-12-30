import { useMemo } from "react"
import { t } from "../../i18n"
import { batchWords, dayText, EXAMPLE, NEVER, type Words } from "./sent-model"

function Groups({ groups }: { groups: readonly Words[] }) {
  return (
    <dl className="grid min-w-0 gap-2.5">
      {groups.map(({ group, lines }) => (
        <div key={group} className="grid min-w-0 gap-x-6 gap-y-0.5 sm:grid-cols-[9rem_minmax(0,1fr)]">
          <dt className="font-medium">{t(`stats.group.${group}`)}</dt>
          <dd className="min-w-0 text-muted-foreground">
            <ul className="grid min-w-0 gap-0.5">
              {lines.map((line) => (
                <li key={line} className="min-w-0 [overflow-wrap:anywhere]">
                  {line}
                </li>
              ))}
            </ul>
          </dd>
        </div>
      ))}
    </dl>
  )
}

/** One batch: plain words, and under them the same letter for letter. */
export function Batch({ body, level: Level = "h4" }: { body: string; level?: "h3" | "h4" }) {
  const words = useMemo(() => batchWords(body), [body])
  return (
    <div className="grid min-w-0 gap-4 text-sm">
      {words ? (
        <>
          <Groups groups={[{ group: "server", lines: words.server }]} />
          {words.days.map((d) => (
            <section key={d.date} className="grid min-w-0 gap-2">
              <Level className="font-medium">{t("stats.sent.day", { date: dayText(d.date) })}</Level>
              <Groups groups={d.groups} />
            </section>
          ))}
        </>
      ) : (
        <p>{t("stats.sent.unread")}</p>
      )}
      <section className="grid min-w-0 gap-2">
        <Level className="font-medium">{t("stats.sent.raw")}</Level>
        <pre
          dir="ltr"
          translate="no"
          className="min-w-0 rounded-xl bg-surface-2 p-3 font-mono text-xs leading-relaxed whitespace-pre-wrap [overflow-wrap:anywhere]"
        >
          {body}
        </pre>
      </section>
    </div>
  )
}

export function Example({ level }: { level?: "h3" | "h4" }) {
  return (
    <div className="grid min-w-0 gap-3">
      <p className="text-sm text-pretty text-muted-foreground">
        <strong className="font-medium text-foreground">{t("stats.sent.example")}.</strong>{" "}
        {t("stats.sent.exampleText")}
      </p>
      <Batch body={EXAMPLE} level={level} />
    </div>
  )
}

export function NeverSent() {
  return (
    <ul className="grid min-w-0 list-disc gap-1.5 ps-5 text-sm text-pretty text-muted-foreground">
      {NEVER.map((what) => (
        <li key={what}>{t(`stats.never.${what}`)}</li>
      ))}
    </ul>
  )
}
