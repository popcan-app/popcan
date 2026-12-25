import { Button, IntegrationOffNotice, NewsArticle, NewsList, PhoneLayout, type NewsListState } from "@popcan/ui"
import { RefreshCw } from "lucide-react"
import { useMemo, useState } from "react"
import { linkNews, linkNewsRead, linkRefresh, linkStatus } from "../api/api.gen"
import { locale, t, type MessageKey } from "../i18n"
import { attempt } from "../lib/act"
import { kit, kitProps } from "../i18n/kit.gen"
import { navigate } from "../lib/router"
import { useNow } from "../lib/use-now"
import { useNarrow } from "../lib/use-narrow"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { ago, emptyReason, type Why } from "./link-model"
import {
  isNewsFilter,
  NEWS_FILTER_LABELS,
  NEWS_FILTERS,
  newsBlocks,
  newsView,
  shownArticle,
  type NewsFilter,
  type NewsLabels,
  type NewsView,
} from "./news-model"

const EMPTY = {
  unpinned: "newsp.empty.unpinned",
  "no-service": "newsp.empty.noService",
  portal: "newsp.empty.description",
  waiting: "newsp.empty.description",
} as const satisfies Record<Why, MessageKey>

const labels: NewsLabels = {
  severity: (s) => t(`newsp.severity.${s}`),
  tag: (k) => t(`newsp.tag.${k}`),
}

export default function Page() {
  const narrow = useNarrow()
  const [filter, setFilter] = useState<NewsFilter>("all")
  const q = useQuery(`link-news-${filter}`, () => linkNews({ filter, locale }), 60_000)
  const status = useQuery("link-status", () => linkStatus(), 60_000)
  const now = useNow(60_000)
  const [opened, setOpened] = useState<NewsView>()
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState(false)
  const data = q.data
  const st = status.data
  const linkOn = st ? st.enabled : !data?.off
  const off = data?.off ?? false

  const items = useMemo(() => (data?.items ?? []).map((n) => newsView(n, now, locale, labels)), [data, now])
  const current = shownArticle(items, opened)

  const reload = () => {
    q.reload()
    status.reload()
  }

  const refresh = async () => {
    setBusy(true)
    setFailed(!(await attempt(() => linkRefresh())))
    setBusy(false)
    reload()
  }

  const open = (id: string) => {
    const item = items.find((n) => n.id === id)
    setOpened(item)
    if (item?.unread) void linkNewsRead({ id }).then(reload, () => undefined)
  }

  const why = emptyReason(st)
  let state: NewsListState = "ready"
  if (!data) state = q.error ? "error" : "loading"
  else if (!off && items.length === 0 && filter === "all" && (why === "portal" || failed)) state = "error"

  const tabs = {
    label: t("news.filter.label"),
    value: filter,
    onChange: (v: string) => {
      if (!isNewsFilter(v)) return
      setFilter(v)
      setOpened(undefined)
    },
    items: NEWS_FILTERS.map((f) => ({ id: f, label: t(NEWS_FILTER_LABELS[f]) })),
  }

  const refreshButton = st?.pinned ? (
    <Button size="sm" variant="flat" disabled={busy} onClick={() => void refresh()}>
      <RefreshCw aria-hidden />
      {t("newsp.refresh")}
    </Button>
  ) : undefined
  const actions =
    st?.pinned && !off && items.length > 0
      ? [
          {
            id: "refresh",
            label: t("newsp.refresh"),
            icon: <RefreshCw aria-hidden />,
            disabled: busy,
            onSelect: () => void refresh(),
          },
        ]
      : undefined

  let emptyTitle = t("news.list.empty.title")
  let emptyDescription = t("news.list.empty.description")
  if (off) {
    emptyTitle = t("news.list.off.title")
    emptyDescription = t("news.list.off.description")
  } else if (filter === "all") {
    emptyTitle = t("newsp.empty.title")
    emptyDescription = t(EMPTY[why])
  }

  const statusText = linkOn
    ? t("news.status.on", {
        count: data?.unread ?? 0,
        ago: st?.fetchedAt ? ago(st.fetchedAt, now, locale) : t("newsp.never"),
      })
    : t("news.status.off")

  return (
    <PageShell
      section="news"
      title={t("news.title")}
      tabs={off ? undefined : tabs}
      status={statusText}
      actions={actions}
      inside={
        opened && !off
          ? { id: opened.id, title: t("news.title"), onBack: () => setOpened(undefined), backLabel: t("newsp.back") }
          : undefined
      }
    >
      <PhoneLayout
        {...kitProps.phoneLayout}
        detailHeader={!narrow}
        view={opened && !off ? "detail" : "list"}
        onBack={() => setOpened(undefined)}
        listWidth="clamp(18rem,40%,26rem)"
        listLabel={t("news.list.label")}
        detailLabel={t("newsp.article.label")}
        list={
          <div className="grid min-w-0 content-start gap-3 p-3">
            {!linkOn ? (
              <IntegrationOffNotice
                title={t("news.off.title")}
                description={t("news.off.description")}
                actionLabel={t("news.off.action")}
                onOpenSettings={() => navigate("/settings/advanced/popcan")}
              />
            ) : null}
            <NewsList
              {...kitProps.newsList}
              cardLabels={kit.newsCard}
              label={t("news.list.label")}
              items={off ? [] : items}
              selectedId={current?.id}
              onOpen={open}
              state={off ? "ready" : state}
              error={q.error && !data ? t("app.error") : t("news.list.error")}
              onRetry={() => (q.error && !data ? reload() : void refresh())}
              emptyTitle={emptyTitle}
              emptyDescription={emptyDescription}
              emptyAction={off ? undefined : refreshButton}
              totalCount={off ? undefined : (data?.total ?? items.length)}
            />
          </div>
        }
        detail={
          <div className="grid max-w-180 min-w-0 gap-4 px-6 pt-5 pb-10 max-md:px-4">
            {current && !off ? (
              <>
                {current.image ? (
                  <img
                    src={current.image}
                    alt=""
                    loading="lazy"
                    decoding="async"
                    className="max-h-80 w-full rounded-xl border border-border object-cover"
                  />
                ) : null}
                <NewsArticle
                  {...kitProps.newsArticle}
                  key={current.id}
                  title={current.title}
                  date={current.date}
                  dateTime={current.dateTime}
                  tag={current.tag}
                  blocks={newsBlocks(current.body)}
                  truncatedLabel={t("news.article.truncated")}
                />
              </>
            ) : null}
          </div>
        }
      />
    </PageShell>
  )
}
