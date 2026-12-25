import {
  AppListLink,
  AppListSkeleton,
  Button,
  Callout,
  ChipGroup,
  Empty,
  Input,
  SegmentedControl,
  SegmentedControlItem,
} from "@popcan/ui"
import { ChevronRight, Search, Smartphone } from "lucide-react"
import { useCallback, useDeferredValue, useEffect, useEffectEvent, useMemo, useState } from "react"
import {
  appsJobs,
  appsStoreSources,
  appsUpdateAll,
  appsUpdatesList,
  type AppOverview,
  type AppRow,
  type AppUpdateView,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { ErrorLine, useAct } from "../../lib/act"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import {
  allRows,
  busyRows,
  errorText,
  FILTERS,
  firstRows,
  isFilter,
  isShow,
  listPath,
  mainHolder,
  phoneLine,
  phoneTrouble,
  sameRows,
  shownApps,
  updateRows,
  type Filter,
  type Show,
} from "../apps-model"
import { PHONE_PATH } from "../phone-view"
import { isLink } from "../store-model"
import { sourceOf, Stores } from "./found"
import { BusyApps, InstalledRows } from "./installed"
import { useMarks } from "./marks"
import { JobsFailed, PhoneNotice, Title, useReloadOn } from "./parts"
import { UpdateExtras } from "./updates"

const TYPING_MS = 400
const JOB_MS = 60_000
const ACTIVE_JOB_MS = 3_000
const MAX_QUERY = 200
const searchIcon = <Search aria-hidden />
const phoneIcon = <Smartphone />
const chevron = <ChevronRight className="rtl:-scale-x-100" />
const NO_ROWS: AppRow[] = []

function useRows(overview: AppOverview | undefined): AppRow[] {
  const [kept, setKept] = useState<{ from: AppOverview | undefined; rows: AppRow[] }>({
    from: undefined,
    rows: NO_ROWS,
  })
  if (kept.from === overview || !overview) return kept.rows
  const next = { from: overview, rows: sameRows(kept.rows, allRows(overview)) }
  setKept(next)
  return next.rows
}

/** The rows a tab shows, and how many it leaves out. */
export function rowsOf(
  show: Show,
  rows: readonly AppRow[],
  filter: Filter,
  q: string,
  updates: readonly AppUpdateView[] = [],
): { shown: AppRow[]; all: number } {
  if (show === "updates") {
    const news = updateRows(rows, updates)
    const shown = q.trim() ? shownApps(news, "yours", q) : news
    return { shown, all: shown.length }
  }
  const found = shownApps(rows, show === "installed" ? filter : "yours", q)
  if (show === "installed") return { shown: found, all: found.length }
  return { shown: firstRows(found), all: found.length }
}

export function AppsList({
  overview,
  failed,
  here,
  show,
  source,
  q,
  filter,
  onFilter,
  reload,
  added,
}: {
  overview: AppOverview | undefined
  failed: boolean
  /** Whether the list is what is open. It stays behind the page of an app, as it was left. */
  here: boolean
  show: Show
  source: string
  q: string
  filter: Filter
  onFilter: (filter: Filter) => void
  reload: () => void
  /** Goes up when a source of apps was added */
  added: number
}) {
  const now = useNow(60_000)
  const rows = useRows(overview)
  const updates = useQuery("apps:updates", () => appsUpdatesList())
  const sources = useQuery("apps:store:sources", () => appsStoreSources())
  const [working, setWorking] = useState(false)
  const jobs = useQuery("apps:jobs", () => appsJobs(), working ? ACTIVE_JOB_MS : JOB_MS)
  const active = (jobs.data?.active.length ?? 0) > 0
  if (working !== active) setWorking(active)
  useReloadOn(overview, updates.reload)
  useReloadOn(overview, jobs.reload)
  useReloadOn(overview?.phone.state, sources.reload)
  const reloadUpdates = updates.reload
  const reloadJobs = jobs.reload
  const changed = useCallback(() => {
    reload()
    reloadUpdates()
    reloadJobs()
  }, [reload, reloadUpdates, reloadJobs])
  const reloadSources = sources.reload
  const found = useCallback(() => {
    reloadSources()
    changed()
  }, [reloadSources, changed])
  useReloadOn(added, found)
  const { marks, start } = useMarks(changed, `${source}:${q}`)
  const all = useAct(changed)
  const [text, setText] = useState(q)
  const [seen, setSeen] = useState(q)
  if (seen !== q) {
    setSeen(q)
    if (text.trim() !== q.trim()) setText(q)
  }
  const look = (next: string) => navigate(listPath(isLink(next) ? "all" : show, source, next.trim()), true)
  const apply = useEffectEvent((next: string) => {
    if (next.trim() !== q.trim()) look(next)
  })
  const typing = here ? text : undefined
  useEffect(() => {
    if (typing === undefined) return undefined
    const id = setTimeout(() => apply(typing), TYPING_MS)
    return () => clearTimeout(id)
  }, [typing])
  const typed = useDeferredValue(text)
  const local = isLink(typed) ? "" : typed
  const { shown, all: count } = useMemo(
    () => rowsOf(show, rows, filter, local, updates.data?.items),
    [show, rows, filter, local, updates.data],
  )
  const busy = useMemo(
    () => (show !== "updates" && local.trim() === "" ? busyRows(rows) : NO_ROWS),
    [show, rows, local],
  )
  const live = overview !== undefined && phoneTrouble(overview.phone) === undefined
  const store = sourceOf(sources.data ?? [], source)
  const label = show === "all" && store ? t("apps.search.with", { store: store.name }) : t("apps.search.label")
  const open = updates.data?.items.filter((u) => !u.job).length ?? 0
  const news = overview?.updates ?? 0
  const list = (
    <InstalledRows
      rows={shown}
      all={rows}
      updates={updates.data}
      jobs={jobs.data}
      marks={marks}
      start={start}
      live={live}
      main={mainHolder(overview?.apps ?? NO_ROWS)}
      here={here}
      reload={changed}
    />
  )
  return (
    <div className="mx-auto grid w-full max-w-225 min-w-0 content-start gap-7 px-5 pt-6 pb-14 @max-3xl/phone-layout:px-4">
      <div className="flex min-w-0 flex-wrap items-center gap-2.5">
        <form
          role="search"
          className="min-w-0 flex-1 basis-60"
          onSubmit={(e) => {
            e.preventDefault()
            look(text)
          }}
        >
          <Input
            type="search"
            aria-label={label}
            placeholder={label}
            start={searchIcon}
            value={text}
            maxLength={MAX_QUERY}
            onChange={(e) => setText(e.target.value)}
          />
        </form>
        <SegmentedControl
          aria-label={t("apps.filter.label")}
          value={show}
          onValueChange={(v) => {
            if (isShow(v)) navigate(listPath(v, source, text.trim()))
          }}
        >
          <SegmentedControlItem value="all">{t("apps.show.all")}</SegmentedControlItem>
          <SegmentedControlItem value="installed">{t("apps.show.installed")}</SegmentedControlItem>
          <SegmentedControlItem value="updates">
            {news > 0 ? t("apps.show.updates", { count: news }) : t("apps.updates.title")}
          </SegmentedControlItem>
        </SegmentedControl>
        {show === "updates" && open > 1 ? (
          <Button variant="neutral" loading={all.busy === "all"} onClick={() => all.act("all", () => appsUpdateAll())}>
            {t("apps.updates.all")}
          </Button>
        ) : null}
      </div>
      <ErrorLine text={all.error} />
      <JobsFailed jobs={jobs} />
      {!overview && failed ? (
        <Callout tone="danger" role="alert" title={t("apps.load.title")}>
          {t("apps.load.text")}
          <Button size="sm" className="mt-2" onClick={reload}>
            {t("common.action.retry")}
          </Button>
        </Callout>
      ) : !overview ? (
        <AppListSkeleton rows={6} />
      ) : (
        <>
          {show === "updates" ? null : <PhoneNotice phone={overview.phone} reload={reload} />}
          {busy.length > 0 ? <BusyApps rows={busy} live={live} /> : null}
          {show === "installed" ? (
            <ChipGroup
              label={t("apps.filter.label")}
              items={FILTERS.map((f) => ({ value: f.value, label: t(f.label) }))}
              value={filter}
              onValueChange={(v) => {
                if (isFilter(v)) onFilter(v)
              }}
            />
          ) : null}
          {shown.length > 0 ? (
            <section className="min-w-0">
              <div className="flex min-w-0 items-center justify-between gap-3">
                <Title>{t(show === "updates" ? "apps.updates.ready" : "apps.yours.title")}</Title>
                {count > shown.length ? (
                  <Button
                    variant="ghost"
                    size="sm"
                    onClick={() => navigate(listPath("installed", source, isLink(text) ? "" : text.trim()))}
                  >
                    {t("apps.row.seeAll", { count })}
                  </Button>
                ) : null}
              </div>
              {list}
            </section>
          ) : show === "updates" && (local.trim() === "" || news === 0) ? null : rows.length === 0 ? (
            <Empty title={t("apps.empty.title")} description={t("apps.empty.text")} />
          ) : show === "all" ? null : (
            <Empty title={t("apps.empty.noMatch")} description={t("apps.empty.noMatchText")} />
          )}
        </>
      )}
      {show === "updates" ? (
        updates.data ? (
          <UpdateExtras
            updates={updates.data}
            phone={overview?.phone}
            onChanged={() => {
              sources.reload()
              changed()
            }}
          />
        ) : updates.error ? (
          <Callout tone="danger" role="alert" title={t("apps.updates.failed")}>
            {errorText(updates.error)}{" "}
            <Button size="sm" onClick={updates.reload}>
              {t("common.action.retry")}
            </Button>
          </Callout>
        ) : (
          <AppListSkeleton rows={3} />
        )
      ) : null}
      {show === "all" ? (
        <Stores
          sources={sources}
          asked={source}
          q={q}
          onSource={(id) => navigate(listPath("all", id, text.trim()), true)}
          known={{ rows, jobs: jobs.data, marks, now }}
          start={start}
        />
      ) : null}
      {overview ? (
        <AppListLink
          icon={phoneIcon}
          end={chevron}
          label={t("apps.phone.title")}
          description={phoneLine(overview.phone)}
          onClick={() => navigate(PHONE_PATH)}
        />
      ) : null}
    </div>
  )
}
