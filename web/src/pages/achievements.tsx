import { AchievementCard, AsyncView, Button, Empty, IntegrationOffNotice, LevelCard, LoadError, Tag } from "@popcan/ui"
import { RefreshCw, Trophy } from "lucide-react"
import { useMemo, useState } from "react"
import { linkAchievements, linkRefresh, linkStatus, statsGet, type LinkAchievement } from "../api/api.gen"
import { has, locale, t, tOr, type MessageKey } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { navigate } from "../lib/router"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { ALL, categoryTabs, freshOnes, inTab, levelOf, unlockedMs } from "./achievements-model"
import { assetSrc, emptyReason, humanize, viewStatus, type Why } from "./link-model"

const EMPTY = {
  unpinned: "achievements.empty.unpinned",
  "no-service": "achievements.empty.noService",
  portal: "achievements.refreshFailed",
  waiting: "achievements.empty.description",
} as const satisfies Record<Why, MessageKey>

function categoryLabel(c: string) {
  if (c === ALL) return t("achievements.category.all")
  const key = `achievements.category.${c}`
  return has(key) ? t(key) : humanize(c)
}

function TabIcon({ d }: { d: string }) {
  return (
    <svg viewBox="0 0 24 24" aria-hidden fill="currentColor">
      <path d={d} />
    </svg>
  )
}

function Badge({ a }: { a: LinkAchievement }) {
  const src = assetSrc(a.preview)
  if (src) return <img src={src} alt="" loading="lazy" decoding="async" className="size-10 object-contain" />
  return a.tabIcon ? <TabIcon d={a.tabIcon} /> : null
}

function Card({ a, counted = true }: { a: LinkAchievement; counted?: boolean }) {
  return (
    <AchievementCard
      {...kitProps.achievementCard}
      name={a.title}
      description={a.description || undefined}
      tier={a.tier}
      unlocked={a.unlocked}
      secret={a.secret}
      icon={<Badge a={a} />}
      points={a.points}
      unlockedAt={unlockedMs(a)}
      locale={locale}
      progress={counted && !a.unlocked && a.target > 0 ? { value: a.current, max: a.target } : undefined}
    />
  )
}

export default function Page() {
  const list = useQuery("link-achievements", () => linkAchievements({ locale }), 60_000)
  const status = useQuery("link-status", () => linkStatus(), 60_000)
  const stats = useQuery("stats", () => statsGet()).data
  const counted = stats?.on !== false
  const now = useNow(60_000)
  const [category, setCategory] = useState(ALL)
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState(false)
  const data = list.data
  const items = useMemo(() => data?.items ?? [], [data])
  const tabsList = useMemo(() => categoryTabs(items), [items])
  const tab = tabsList.includes(category) ? category : ALL
  const shown = items.filter((a) => inTab(a, tab))
  const fresh = freshOnes(items, now)

  const refresh = async () => {
    setBusy(true)
    setFailed(false)
    try {
      await linkRefresh()
    } catch {
      setFailed(true)
    }
    setBusy(false)
    list.reload()
    status.reload()
  }

  const tabs =
    tabsList.length > 2 && !data?.off
      ? {
          label: t("achievements.category.label"),
          value: tab,
          onChange: setCategory,
          items: tabsList.map((c) => ({ id: c, label: categoryLabel(c) })),
        }
      : undefined

  const refreshButton = status.data?.pinned ? (
    <Button size="sm" variant="flat" disabled={busy || data?.off} onClick={() => void refresh()}>
      <RefreshCw aria-hidden />
      {t("achievements.refresh")}
    </Button>
  ) : undefined
  const actions =
    status.data?.pinned && data && !data.off && items.length > 0
      ? [
          {
            id: "refresh",
            label: t("achievements.refresh"),
            icon: <RefreshCw aria-hidden />,
            disabled: busy,
            onSelect: () => void refresh(),
          },
        ]
      : undefined

  const why = emptyReason(status.data)
  const lv = data ? levelOf(data.points, data.maxPoints) : undefined

  let body
  if (data?.off) {
    body = (
      <div className="grid max-w-220 min-w-0 px-4 py-4 md:px-4.5">
        <IntegrationOffNotice
          title={t("achievements.off.title")}
          description={t("achievements.off.description")}
          actionLabel={t("achievements.off.action")}
          onOpenSettings={() => navigate("/settings/advanced/popcan")}
        />
      </div>
    )
  } else {
    body = (
      <AsyncView
        {...kitProps.asyncView}
        status={viewStatus({ error: list.error, hasData: !!data, empty: items.length === 0 })}
        error={<LoadError {...kitProps.loadError} title={t("app.error")} onRetry={list.reload} />}
        empty={
          <Empty
            icon={<Trophy />}
            title={t("achievements.empty.title")}
            description={t(EMPTY[why])}
            action={refreshButton}
          />
        }
        className="grid min-w-0 gap-4 px-4 py-4 md:px-4.5"
      >
        {counted ? null : <p className="text-sm text-pretty text-muted-foreground">{t("achievements.statsOff")}</p>}
        {data && lv && counted ? (
          <LevelCard
            {...kitProps.levelCard}
            level={lv.level}
            title={tOr(`achievements.levelName.level${lv.level}`, String(lv.level))}
            points={data.points}
            nextLevelPoints={lv.next}
            description={t("achievements.level.text", {
              earned: data.unlocked,
              total: items.length,
              points: lv.toNext,
            })}
          >
            {fresh.map((a) => (
              <div key={a.slug} className="grid w-80 max-w-full min-w-0 justify-items-start gap-1.5">
                <div className="w-full min-w-0">
                  <Card a={a} />
                </div>
                <Tag tone="agent">{t("achievements.fresh")}</Tag>
              </div>
            ))}
          </LevelCard>
        ) : null}
        {data && !data.identity && counted ? (
          <p className="text-sm text-muted-foreground">{t("achievements.noIdentity")}</p>
        ) : null}
        {failed ? <p className="text-sm text-danger">{t("achievements.refreshFailed")}</p> : null}
        <ul className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(min(17.5rem,100%),1fr))] gap-2.5">
          {shown.map((a) => (
            <li key={a.slug} className="min-w-0">
              <Card a={a} counted={counted} />
            </li>
          ))}
        </ul>
      </AsyncView>
    )
  }

  return (
    <PageShell
      section="achievements"
      title={t("achievements.page.title")}
      status={
        data && !data.off ? t("achievements.page.subtitle", { points: data.points, max: data.maxPoints }) : undefined
      }
      tabs={tabs}
      actions={actions}
    >
      {body}
    </PageShell>
  )
}
