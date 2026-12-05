import {
  AchievementCard,
  Button,
  Empty,
  LevelRing,
  LoadError,
  SegmentedControl,
  SegmentedControlItem,
} from "@popcan/ui"
import { RefreshCw, Settings, Trophy } from "lucide-react"
import { useMemo, useState } from "react"
import { linkAchievements, linkRefresh, linkStatus, type LinkAchievement } from "../api/api.gen"
import { has, locale, t } from "../i18n"
import { navigate } from "../lib/router"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { kitProps } from "../i18n/kit.gen"

const ALL = "all"

function categoryLabel(c: string) {
  const key = `achievements.category.${c}`
  return has(key) ? t(key) : c
}

function TabIcon({ d }: { d: string }) {
  return (
    <svg viewBox="0 0 24 24" aria-hidden fill="currentColor">
      <path d={d} />
    </svg>
  )
}

function Card({ a }: { a: LinkAchievement }) {
  const labels = useMemo(
    () => ({
      ...kitProps.achievementCard.labels,
      tiers: {
        bronze: t("achievements.tier.bronze"),
        silver: t("achievements.tier.silver"),
        gold: t("achievements.tier.gold"),
        platinum: t("achievements.tier.platinum"),
      },
      locked: t("achievements.locked"),
      unlocked: t("achievements.unlocked"),
      hidden: t("achievements.hidden"),
      points: (points: number) => t("achievements.points", { points }),
      progress: (value: number, max: number) => t("achievements.progress", { value, max }),
    }),
    [],
  )
  return (
    <AchievementCard
      {...kitProps.achievementCard}
      name={a.hidden ? t("achievements.hiddenName") : a.title}
      description={a.hidden ? undefined : a.description}
      tier={a.tier}
      unlocked={a.unlocked}
      icon={<TabIcon d={a.tabIcon} />}
      points={a.points}
      unlockedText={a.unlockedAt}
      progress={!a.unlocked && a.target > 0 ? { value: a.current, max: a.target } : undefined}
      labels={labels}
    />
  )
}

export default function Page() {
  const list = useQuery("link-achievements", () => linkAchievements({ locale }), 60_000)
  const status = useQuery("link-status", () => linkStatus(), 60_000)
  const [category, setCategory] = useState(ALL)
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState(false)
  const data = list.data
  const items = data?.items ?? []
  const categories = [...new Set(items.map((a) => a.category))].toSorted()
  const shown = items.filter((a) => category === ALL || a.category === category)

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
    categories.length > 1 ? (
      <SegmentedControl aria-label={t("achievements.category.label")} value={category} onValueChange={setCategory}>
        <SegmentedControlItem value={ALL}>{t("achievements.category.all")}</SegmentedControlItem>
        {categories.map((c) => (
          <SegmentedControlItem key={c} value={c}>
            {categoryLabel(c)}
          </SegmentedControlItem>
        ))}
      </SegmentedControl>
    ) : undefined

  const refreshButton = (
    <Button size="sm" variant="flat" disabled={busy || data?.off} onClick={() => void refresh()}>
      <RefreshCw aria-hidden />
      {t("achievements.refresh")}
    </Button>
  )

  let body
  if (list.error && !data) {
    body = <LoadError {...kitProps.loadError} title={t("app.error")} onRetry={list.reload} />
  } else if (data?.off) {
    body = (
      <Empty
        icon={<Trophy />}
        title={t("achievements.off.title")}
        description={t("achievements.off.description")}
        action={
          <Button size="sm" onClick={() => navigate("/settings/link")}>
            <Settings aria-hidden />
            {t("achievements.off.action")}
          </Button>
        }
      />
    )
  } else if (data && items.length === 0) {
    body = (
      <Empty
        icon={<Trophy />}
        title={t("achievements.empty.title")}
        description={
          status.data && !status.data.pinned ? t("achievements.empty.unpinned") : t("achievements.empty.description")
        }
        action={status.data?.pinned ? refreshButton : undefined}
      />
    )
  } else if (data) {
    body = (
      <div className="grid min-w-0 gap-4 px-4.5 py-4">
        <section className="flex min-w-0 flex-wrap items-center gap-4">
          <LevelRing
            level={data.unlocked}
            value={data.points}
            max={Math.max(1, data.maxPoints)}
            label={t("achievements.ring", { points: data.points, max: data.maxPoints })}
            caption={t("achievements.ringCaption")}
            tone="brand"
          />
          <div className="grid min-w-0 flex-1 basis-64 gap-0.5">
            <p className="text-sm font-semibold">
              {t("achievements.summary", { unlocked: data.unlocked, total: items.length })}
            </p>
            <p className="max-w-[64ch] text-sm text-muted-foreground">
              {data.identity
                ? t("achievements.identity", { id: data.shortId ?? "", instances: data.instances })
                : t("achievements.noIdentity")}
            </p>
            {failed && <p className="text-sm text-danger">{t("achievements.refreshFailed")}</p>}
          </div>
        </section>
        <ul className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(min(17.5rem,100%),1fr))] gap-2.5">
          {shown.map((a) => (
            <li key={a.slug} className="min-w-0">
              <Card a={a} />
            </li>
          ))}
        </ul>
      </div>
    )
  }

  return (
    <PageShell
      section="achievements"
      subtitle={
        data && !data.off ? t("achievements.subtitle", { points: data.points, max: data.maxPoints }) : undefined
      }
      tabs={tabs}
      actions={data && !data.off && items.length > 0 ? refreshButton : undefined}
    >
      {body}
    </PageShell>
  )
}
