import {
  AppList,
  AppListGroup,
  AppListItem,
  AppListLink,
  AppListSkeleton,
  Button,
  ChipGroup,
  Empty,
  groupApps,
  Input,
  LoadError,
} from "@popcan/ui"
import { ArrowUp, ChevronRight, LayoutGrid, Plus, Smartphone } from "lucide-react"
import { useMemo, useState } from "react"
import type { AppOverview } from "../../api/api.gen"
import { t } from "../../i18n"
import { kit, kitProps } from "../../i18n/kit.gen"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import {
  allRows,
  appPath,
  BOARD_PATH,
  FILTERS,
  isFilter,
  jobShare,
  lineOf,
  phoneLine,
  phoneTrouble,
  shownApps,
  stateOf,
  type AppsView,
  type Filter,
} from "../apps-model"
import { lookOf } from "./look"

const updateIcon = <ArrowUp />
const boardIcon = <LayoutGrid />
const phoneIcon = <Smartphone />
const chevron = <ChevronRight className="rtl:-scale-x-100" />

export function Rail({
  overview,
  error,
  onRetry,
  view,
}: {
  overview: AppOverview | undefined
  error: boolean
  onRetry: () => void
  view: AppsView
}) {
  const now = useNow(60_000)
  const [query, setQuery] = useState("")
  const [filter, setFilter] = useState<Filter>("yours")
  const filters = useMemo(() => FILTERS.map((f) => ({ value: f.value, label: t(f.label) })), [])
  const rows = useMemo(() => (overview ? allRows(overview) : []), [overview])
  const groups = useMemo(
    () => groupApps(shownApps(rows, filter, query).map((row) => ({ row, state: stateOf(row) }))),
    [rows, filter, query],
  )
  const current = view.kind === "app" ? view.app : undefined
  const icons = overview ? phoneTrouble(overview.phone) === undefined : false
  const header = (
    <>
      <div className="flex min-w-0 items-center justify-between gap-2">
        <h2 className="min-w-0 truncate text-title font-semibold">{t("apps.page.title")}</h2>
        <Button size="sm" variant="primary" onClick={() => navigate("/apps/install")}>
          <Plus aria-hidden />
          {t("apps.page.install")}
        </Button>
      </div>
      <Input
        type="search"
        aria-label={t("apps.search.label")}
        placeholder={t("apps.search.label")}
        value={query}
        maxLength={100}
        onChange={(e) => setQuery(e.target.value)}
      />
      <ChipGroup
        items={filters}
        label={t("apps.filter.label")}
        value={filter}
        onValueChange={(v) => {
          if (isFilter(v)) setFilter(v)
        }}
      />
    </>
  )
  const footer = (
    <AppListLink
      icon={phoneIcon}
      end={chevron}
      label={t("apps.phone.title")}
      description={overview ? phoneLine(overview.phone) : undefined}
      selected={view.kind === "phone"}
      onClick={() => navigate("/apps/phone")}
    />
  )
  return (
    <AppList
      label={t("apps.list.yours")}
      aria-busy={(!overview && !error) || undefined}
      header={header}
      footer={footer}
    >
      <AppListLink
        icon={boardIcon}
        label={t("apps.board.link")}
        selected={view.kind === "board"}
        onClick={() => navigate(BOARD_PATH)}
      />
      {overview && overview.updates > 0 ? (
        <AppListLink
          tone="ok"
          icon={updateIcon}
          label={t("apps.updates.count", { count: overview.updates })}
          selected={view.kind === "updates"}
          onClick={() => navigate("/apps/updates")}
        />
      ) : null}
      {!overview && error ? (
        <LoadError {...kitProps.loadError} onRetry={onRetry} />
      ) : !overview ? (
        <AppListSkeleton rows={8} />
      ) : groups.length === 0 ? (
        rows.length === 0 ? (
          <Empty title={t("apps.empty.title")} description={t("apps.empty.text")} />
        ) : filter === "updates" && query.trim() === "" ? (
          <Empty title={t("apps.empty.noUpdates")} description={t("apps.empty.noUpdatesText")} />
        ) : (
          <Empty title={t("apps.empty.noMatch")} description={t("apps.empty.noMatchText")} />
        )
      ) : (
        groups.map((group) => (
          <AppListGroup
            key={group.id}
            label={kit.appGroup[group.id]}
            tone={group.id === "needs-you" ? "warn" : group.id === "in-use" ? "agent" : "neutral"}
          >
            {group.apps.map(({ row, state }) => (
              <AppListItem
                {...kitProps.appListItem}
                {...lookOf(row, icons)}
                key={row.app}
                state={state}
                line={lineOf(row, now)}
                unread={state === "ready" && row.unread > 0 ? row.unread : undefined}
                update={row.update !== undefined}
                progress={state === "installing" && row.job ? jobShare(row.job) : undefined}
                selected={row.app === current}
                onClick={() => navigate(appPath(row.app))}
              />
            ))}
          </AppListGroup>
        ))
      )}
    </AppList>
  )
}
