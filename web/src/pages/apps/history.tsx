import { AppHistory, AppHistorySkeleton, Button, Callout, Empty, Panel } from "@popcan/ui"
import { useState } from "react"
import { appsHistory, type AppEvent } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { clock, dayOf, shortDate } from "../../lib/format"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { chatPath } from "../agent-model"
import { errorText, eventText, isRight, mergeEvents } from "../apps-model"
import type { TabProps } from "./now"
import { ErrorLine } from "../../lib/act"
import { Page, Title, useReloadOn } from "./parts"
import { taskPath } from "../tasks-model"

interface Older {
  items: AppEvent[]
  next?: string
}

function dayText(at: number, now: number): string {
  const day = dayOf(at, now)
  return day === "earlier" ? shortDate(at) : t(`common.time.${day}`)
}

export function HistoryTab({ row, stamp }: TabProps) {
  const now = useNow(60_000)
  const first = useQuery(`apps:history:${row.app}`, () => appsHistory({ app: row.app }))
  useReloadOn(stamp, first.reload)
  const [older, setOlder] = useState<Older>()
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string>()
  const next = older ? older.next : first.data?.next
  const more = () => {
    if (!next || loading) return
    setLoading(true)
    setError(undefined)
    appsHistory({ app: row.app, page: next })
      .then((p) =>
        setOlder((o) => ({ items: mergeEvents([o?.items ?? [], first.data?.items ?? [], p.items]), next: p.next })),
      )
      .catch((e: unknown) => setError(errorText(e)))
      .finally(() => setLoading(false))
  }
  const events = mergeEvents([first.data?.items ?? [], older?.items ?? []]).toSorted((a, b) => b.at - a.at)
  return (
    <Page>
      <Panel as="section" padding="lg" className="gap-4" aria-busy={(first.loading && !first.data) || undefined}>
        <Title>{t("apps.history.title")}</Title>
        {first.data ? (
          events.length === 0 ? (
            <Empty title={t("apps.history.empty")} description={t("apps.history.emptyText")} />
          ) : (
            <AppHistory
              {...kitProps.appHistory}
              entries={events.map((e) => {
                const text = eventText(e)
                return {
                  id: e.id,
                  day: dayText(e.at, now),
                  time: clock(e.at),
                  dateTime: new Date(e.at * 1000).toISOString(),
                  actor: text.actor,
                  title: text.title,
                  detail: text.detail,
                  href:
                    text.link && "chat" in text.link
                      ? chatPath(text.link.chat)
                      : text.link
                        ? taskPath(text.link.task)
                        : undefined,
                }
              })}
              more={{ hasMore: next !== undefined, onLoadMore: more, loading, label: t("apps.history.older") }}
            />
          )
        ) : isRight(first.error) ? (
          <Callout tone="neutral" title={t("apps.history.noRight")}>
            {t("apps.history.noRightText")}
          </Callout>
        ) : first.error ? (
          <Callout tone="danger" role="alert" title={t("apps.history.failed")}>
            <Button size="sm" onClick={first.reload}>
              {t("common.action.retry")}
            </Button>
          </Callout>
        ) : (
          <AppHistorySkeleton />
        )}
        <ErrorLine text={error} />
      </Panel>
    </Page>
  )
}
