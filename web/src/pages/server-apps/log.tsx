import { useState } from "react"
import { serverAppsLogs, type ServerAppDetail, type ServerAppLogLine } from "../../api/api.gen"
import { t } from "../../i18n"
import { copy } from "../../lib/act"
import { clock } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import { useQuery } from "../../lib/use-query"
import { Act, Choose, Quiet } from "../settings/quiet"

const MOST = 500
const ALL = "*"

const timeOf = (l: ServerAppLogLine) => {
  const at = Date.parse(l.at)
  return Number.isNaN(at) ? "" : clock(at / 1000)
}

export function AppLog({ detail }: { detail: ServerAppDetail }) {
  const [part, setPart] = useState(ALL)
  const q = useQuery(
    `server-app-log:${detail.id}:${part}`,
    () => serverAppsLogs({ app: detail.id, service: part === ALL ? undefined : part, most: MOST }),
    5000,
  )
  const lines = q.data?.lines ?? []
  return (
    <section aria-label={t("serverapps.log.title")} className="grid min-w-0 gap-4">
      <Quiet>{t("serverapps.log.about")}</Quiet>
      <div className="flex flex-wrap items-center justify-between gap-2">
        {detail.services.length > 1 ? (
          <Choose
            label={t("serverapps.log.part")}
            value={part}
            onValueChange={setPart}
            options={[
              { value: ALL, label: t("serverapps.log.all") },
              ...detail.services.map((s) => ({ value: s.name, label: s.name })),
            ]}
            className="ms-0"
          />
        ) : (
          <span />
        )}
        <Act
          disabled={lines.length === 0}
          onClick={() => copy(lines.map((l) => `${l.at} ${l.service} ${l.text}`).join("\n"))}
        >
          {t("serverapps.log.copy")}
        </Act>
      </div>
      <Loaded q={q}>
        {(log) =>
          log.lines.length === 0 ? (
            <Quiet>{t("serverapps.log.empty")}</Quiet>
          ) : (
            <ol
              dir="ltr"
              translate="no"
              aria-label={t("serverapps.log.title")}
              // oxlint-disable-next-line jsx-a11y/no-noninteractive-tabindex
              tabIndex={0}
              className="max-h-[70dvh] min-w-0 overflow-auto rounded-lg bg-hover py-2 font-mono text-xs leading-relaxed [scrollbar-width:thin]"
            >
              {log.lines.map((l, i) => (
                // oxlint-disable-next-line react/no-array-index-key
                <li key={`${l.at}:${i}`} className={l.error ? "flex gap-3 px-3 text-danger" : "flex gap-3 px-3"}>
                  <span className="shrink-0 text-muted-foreground tabular-nums">{timeOf(l)}</span>
                  <span className="min-w-0 whitespace-pre-wrap [overflow-wrap:anywhere]">
                    {l.error && <span className="sr-only">{t("serverapps.log.error")}: </span>}
                    {l.text}
                  </span>
                </li>
              ))}
            </ol>
          )
        }
      </Loaded>
    </section>
  )
}
