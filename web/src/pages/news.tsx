import {
  Button,
  IntegrationOffNotice,
  NewsArticle,
  NewsList,
  SegmentedControl,
  SegmentedControlItem,
  SettingsGroup,
  SettingsRow,
  Switch,
  type NewsListState,
} from "@popcan/ui"
import { Globe, Newspaper, RefreshCw, Trophy } from "lucide-react"
import { useMemo, useState } from "react"
import { linkDdnsStatus, linkNews, linkNewsRead, linkRefresh, linkStatus, settingsPut } from "../api/api.gen"
import { locale, t, type MessageKey } from "../i18n"
import { kit, kitProps } from "../i18n/kit.gen"
import { navigate } from "../lib/router"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { needsReauth, Reauth } from "../shell/reauth"
import { ddnsSummary, panelAddress } from "./ddns-model"
import { ago, emptyReason, type Why } from "./link-model"
import {
  isNewsFilter,
  NEWS_FILTER_LABELS,
  NEWS_FILTERS,
  newsBlocks,
  newsView,
  pickSelected,
  type NewsFilter,
  type NewsLabels,
} from "./news-model"

const EMPTY = {
  unpinned: "newsp.empty.unpinned",
  "no-service": "newsp.empty.noService",
  portal: "newsp.empty.description",
  waiting: "newsp.empty.description",
} as const satisfies Record<Why, MessageKey>

const newsIcon = <Newspaper />
const trophyIcon = <Trophy />
const relayIcon = <Globe />

const labels: NewsLabels = {
  severity: (s) => t(`newsp.severity.${s}`),
  tag: (k) => t(`newsp.tag.${k}`),
}

export default function Page() {
  const [filter, setFilter] = useState<NewsFilter>("all")
  const q = useQuery(`link-news-${filter}`, () => linkNews({ filter, locale }), 60_000)
  const status = useQuery("link-status", () => linkStatus(), 60_000)
  const relay = useQuery("link-ddns", () => linkDdnsStatus(), 60_000)
  const address = panelAddress(relay.data)
  const now = useNow(60_000)
  const [selected, setSelected] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState(false)
  const [reauth, setReauth] = useState<null | (() => void)>(null)
  const data = q.data
  const st = status.data
  const linkOn = st ? st.enabled : !data?.off
  const off = data?.off ?? false

  const items = useMemo(() => (data?.items ?? []).map((n) => newsView(n, now, locale, labels)), [data, now])
  const currentId = pickSelected(items, selected)
  const current = items.find((n) => n.id === currentId)

  const reload = () => {
    q.reload()
    status.reload()
    relay.reload()
  }

  const refresh = async () => {
    setBusy(true)
    setFailed(false)
    try {
      await linkRefresh()
    } catch {
      setFailed(true)
    }
    setBusy(false)
    reload()
  }

  const open = (id: string) => {
    setSelected(id)
    if (items.some((n) => n.id === id && n.unread)) void linkNewsRead({ id }).then(reload, () => undefined)
  }

  const toggle = async (key: string, on: boolean) => {
    try {
      await settingsPut({ key }, { value: on ? "true" : "false" })
    } catch (e) {
      if (needsReauth(e)) setReauth(() => () => void toggle(key, on))
      return
    }
    reload()
  }

  const why = emptyReason(st)
  let state: NewsListState = "ready"
  if (!data) state = q.error ? "error" : "loading"
  else if (!off && items.length === 0 && filter === "all" && (why === "portal" || failed)) state = "error"

  const tabs = useMemo(
    () => (
      <SegmentedControl
        aria-label={t("news.filter.label")}
        value={filter}
        onValueChange={(v) => isNewsFilter(v) && setFilter(v)}
      >
        {NEWS_FILTERS.map((f) => (
          <SegmentedControlItem key={f} value={f}>
            {t(NEWS_FILTER_LABELS[f])}
          </SegmentedControlItem>
        ))}
      </SegmentedControl>
    ),
    [filter],
  )

  const refreshButton = st?.pinned ? (
    <Button size="sm" variant="flat" disabled={busy} onClick={() => void refresh()}>
      <RefreshCw aria-hidden />
      {t("newsp.refresh")}
    </Button>
  ) : undefined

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
      subtitle={t("news.subtitle")}
      tabs={off ? undefined : tabs}
      status={statusText}
      actions={!off && items.length > 0 ? refreshButton : undefined}
    >
      <div className="grid h-full min-h-0 grid-cols-[minmax(18rem,26rem)_minmax(0,1fr)]">
        <div className="grid min-h-0 content-start gap-3 overflow-y-auto border-e border-border bg-background p-3">
          {!linkOn ? (
            <IntegrationOffNotice
              title={t("news.off.title")}
              description={t("news.off.description")}
              actionLabel={t("news.off.action")}
              onOpenSettings={() => navigate("/settings/link")}
            />
          ) : off ? (
            <IntegrationOffNotice
              title={t("newsp.newsOff.title")}
              description={t("newsp.newsOff.description")}
              actionLabel={t("news.off.action")}
              onOpenSettings={() => navigate("/settings/link")}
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
          <SettingsGroup title={t("news.link.title")}>
            <SettingsRow
              icon={newsIcon}
              iconTone="primary"
              label={t("news.link.news.label")}
              description={t("news.link.news.description")}
            >
              <Switch
                aria-label={t("news.link.news.aria")}
                checked={st?.news ?? false}
                disabled={!st?.enabled}
                onCheckedChange={(v) => void toggle("link.news", v)}
              />
            </SettingsRow>
            <SettingsRow
              icon={trophyIcon}
              iconTone="agent"
              label={t("news.link.achievements.label")}
              description={t("news.link.achievements.description")}
            >
              <Switch
                aria-label={t("news.link.achievements.label")}
                checked={st?.achievements ?? false}
                disabled={!st?.enabled}
                onCheckedChange={(v) => void toggle("link.achievements", v)}
              />
            </SettingsRow>
            <SettingsRow
              icon={relayIcon}
              iconTone="ok"
              label={t("news.link.relay.label")}
              description={
                address
                  ? t("news.link.relay.description", { address })
                  : t(relay.data?.on ? ddnsSummary(relay.data).key : "ddns.row.description")
              }
            >
              <Switch
                aria-label={t("news.link.relay.label")}
                checked={relay.data?.on ?? false}
                disabled={!st?.enabled || !relay.data}
                onCheckedChange={(v) => void toggle("link.ddns", v)}
              />
            </SettingsRow>
          </SettingsGroup>
        </div>
        <div className="min-h-0 overflow-y-auto">
          <div className="grid max-w-180 min-w-0 gap-4 px-6 pt-5 pb-10">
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
        </div>
      </div>
      <Reauth
        open={reauth !== null}
        onOpenChange={(o) => !o && setReauth(null)}
        onDone={() => {
          const r = reauth
          setReauth(null)
          r?.()
        }}
      />
    </PageShell>
  )
}
