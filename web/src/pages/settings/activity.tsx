import { Tag } from "@popcan/ui"
import { useMemo, useState } from "react"
import { auditList, tokensList, type AuditEntry } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { download } from "../../lib/download"
import { clock } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import { useQuery } from "../../lib/use-query"
import type { BodyProps } from "./body"
import { ByDay } from "./by-day"
import { useHead } from "./head"
import { actorOf } from "./model"
import { Act, Quiet } from "./quiet"

const PAGE = 50

function Entry({ entry: { at, action, target, status }, who }: { entry: AuditEntry; who: string }) {
  return (
    <li className="grid min-h-11 min-w-0 grid-cols-[4rem_9rem_minmax(0,1fr)_auto] items-center gap-x-3 py-2.5 max-md:grid-cols-[4rem_minmax(0,1fr)_auto]">
      <time className="text-muted-foreground tabular-nums">{clock(at)}</time>
      <bdi className="min-w-0 text-muted-foreground [overflow-wrap:anywhere] max-md:col-span-2">{who}</bdi>
      <span dir="ltr" className="min-w-0 font-mono text-xs [overflow-wrap:anywhere] max-md:col-start-2">
        {action} {target}
      </span>
      {(status ?? 0) >= 400 && <Tag tone="danger">{t("settings.panel.audit.refused")}</Tag>}
    </li>
  )
}

export function Activity({ now }: BodyProps) {
  const tokens = useQuery("settings-tokens", () => tokensList())
  const first = useQuery("settings-audit", () => auditList({ limit: PAGE }))
  const [more, setMore] = useState<{ entries: AuditEntry[]; full: boolean }>()
  const keep = first.data?.keepDays
  useHead(
    useMemo(
      () => ({
        description: keep ? t("settings.privacy.audit.intro", { count: keep }) : t("settings.map.activity.about"),
        aside: (
          <Act onClick={() => void attempt(() => download("/api/v1/audit/export", "popcan-audit.jsonl"))}>
            {t("common.action.download")}
          </Act>
        ),
      }),
      [keep],
    ),
  )
  const nameOf = (actor: string) => {
    const who = actorOf(actor, tokens.data ?? [])
    return who.kind === "owner" ? t("settings.panel.audit.you") : who.name
  }
  return (
    <div className="grid min-w-0 gap-3">
      <Loaded q={first}>
        {(page) => {
          const entries = [...page.entries, ...(more?.entries ?? [])]
          const last = entries.at(-1)
          return (
            <>
              {!last && <Quiet>{t("settings.panel.audit.empty")}</Quiet>}
              <ByDay list={entries} at={(e) => e.at} now={now}>
                {(e) => <Entry key={e.id} entry={e} who={nameOf(e.actor)} />}
              </ByDay>
              {last && (more ? more.full : page.entries.length === PAGE) && (
                <Act
                  className="justify-self-start"
                  onClick={() =>
                    void attempt(async () => {
                      const older = await auditList({ before: last.id, limit: PAGE })
                      setMore({
                        entries: [...(more?.entries ?? []), ...older.entries],
                        full: older.entries.length === PAGE,
                      })
                    })
                  }
                >
                  {t("settings.panel.audit.more")}
                </Act>
              )}
            </>
          )
        }}
      </Loaded>
    </div>
  )
}
