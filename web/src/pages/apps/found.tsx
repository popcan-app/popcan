import {
  Button,
  Callout,
  ChipGroup,
  Empty,
  LoadMore,
  StoreResult,
  StoreResultList,
  StoreResultSkeleton,
  StoreRow,
  StoreRowList,
} from "@popcan/ui"
import { useEffect, useEffectEvent, useState } from "react"
import {
  appsJobsCancel,
  appsStoreApp,
  appsStoreInstall,
  appsStoreSearch,
  appsUpdate,
  type CatalogueInfo,
  type StoreEntry,
  type StorePage as Found,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, ErrorLine } from "../../lib/act"
import { pollWhileShown } from "../../lib/page-visible"
import { navigate } from "../../lib/router"
import { useQuery, type Query } from "../../lib/use-query"
import { appPath, canCancel, errorText } from "../apps-model"
import {
  entryFacts,
  entryStatus,
  firstSource,
  jobOf,
  pictureUrl,
  recents,
  storePath,
  storeState,
  unavailableText,
  updateUsers,
  type Known,
  type Mark,
} from "../store-model"
import { StoreTrouble, Title } from "./parts"

const READING_MS = 4_000
const MAX_QUERY = 200

interface Marked {
  known: Known
  start: (pkg: string, run: () => Promise<Mark>) => void
}

/** Installs what the store suggests with the start choices nobody changed, or says why the phone can not have it. */
export async function installEntry(e: Pick<StoreEntry, "source" | "id" | "name">): Promise<Mark> {
  const { app, unavailable } = await appsStoreApp({ source: e.source, id: e.id })
  if (!app) return { kind: "failed", reason: unavailableText(unavailable ?? "refused", e.name).title }
  const state = storeState(app, undefined, Date.now())
  if (state.kind === "unavailable") return { kind: "blocked", reason: state.reason ?? t("apps.store.no.other") }
  if (state.kind === "installed") return { kind: "blocked", reason: t("apps.job.failed.already") }
  const job = await appsStoreInstall(
    { source: app.source },
    { id: app.id, users: state.kind === "update" ? updateUsers(app) : undefined },
  )
  return { kind: "started", job: job.id }
}

export function Entries({ items, known, start }: Marked & { items: readonly StoreEntry[] }) {
  return (
    <StoreRowList columns={2}>
      {items.map((e) => {
        const job = jobOf(known.jobs, e.package)
        const copy = known.rows.find((r) => r.package === e.package)
        return (
          <StoreRow
            {...kitProps.storeRow}
            actionLabels={kitProps.appUpdateAction.labels}
            key={`${e.source}/${e.id}`}
            name={e.name || e.package}
            iconSrc={pictureUrl(e.icon.ref)}
            maker={e.developer}
            line={e.summary}
            facts={entryFacts(e)}
            status={entryStatus(e, known)}
            href={storePath(e.source, e.id)}
            onInstall={() => start(e.package, () => installEntry(e))}
            onUpdate={() =>
              start(e.package, async () => ({
                kind: "started",
                job: (await appsUpdate({ package: e.package })).id,
              }))
            }
            onCancel={job && canCancel(job) ? () => void attempt(() => appsJobsCancel({ job: job.id })) : undefined}
            onOpenApp={() => navigate(appPath(copy?.app ?? e.package))}
          />
        )
      })}
    </StoreRowList>
  )
}

function Recents() {
  const [list] = useState(recents)
  if (list.length === 0) return null
  return (
    <section className="grid min-w-0 gap-3">
      <Title>{t("apps.install.recent")}</Title>
      <StoreResultList>
        {list.map((r) => (
          <StoreResult
            {...kitProps.storeResult}
            key={`${r.source}/${r.id}`}
            name={r.name}
            iconSrc={pictureUrl(r.icon)}
            summary={r.summary}
            href={storePath(r.source, r.id)}
          />
        ))}
      </StoreResultList>
    </section>
  )
}

function Results({
  source,
  q,
  known,
  start,
  onSourceRead,
}: Marked & {
  source: CatalogueInfo
  q: string
  onSourceRead: () => void
}) {
  const first = useQuery(`apps:store:${source.id}:${q}`, () => appsStoreSearch({ source: source.id, q }))
  const [more, setMore] = useState<Found>()
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string>()
  const data = first.data
  const found = data?.found
  const reason = data?.unavailable
  useEffect(() => {
    if (found) navigate(storePath(found.source, found.id), true)
  }, [found])
  const again = useEffectEvent(() => {
    first.reload()
    onSourceRead()
  })
  useEffect(() => {
    if (reason !== "loading") return undefined
    return pollWhileShown(() => again(), READING_MS)
  }, [reason])
  if (found || (first.loading && !data))
    return (
      <StoreResultList aria-busy>
        {[0, 1, 2, 3, 4, 5].map((i) => (
          <StoreResultSkeleton key={i} />
        ))}
      </StoreResultList>
    )
  if (!data)
    return (
      <Callout tone="danger" role="alert" title={t("apps.source.unreachable", { name: source.name })}>
        {first.error ? errorText(first.error) : null}{" "}
        <Button size="sm" onClick={first.reload}>
          {t("common.action.retry")}
        </Button>
      </Callout>
    )
  if (reason) return <StoreTrouble reason={reason} name={source.name} reload={first.reload} />
  const seen = new Set<string>()
  const items = [...data.items, ...(more?.items ?? [])].filter((e) => !seen.has(e.id) && seen.add(e.id))
  if (items.length === 0)
    return q === "" ? (
      <p className="text-sm text-muted-foreground">{t("apps.install.typeName", { store: source.name })}</p>
    ) : (
      <Empty title={t("apps.install.nothing", { source: source.name })} description={t("apps.install.nothingText")} />
    )
  const next = more ? more.next : data.next
  const loadMore = () => {
    if (!next || loading) return
    setLoading(true)
    setError(undefined)
    appsStoreSearch({ source: source.id, q, page: next })
      .then((p) => setMore((m) => ({ ...p, items: [...(m?.items ?? []), ...p.items] })))
      .catch((e: unknown) => setError(errorText(e)))
      .finally(() => setLoading(false))
  }
  return (
    <section className="grid min-w-0 gap-3">
      <Title>{t(q === "" ? "apps.install.newest" : "apps.install.found")}</Title>
      <Entries items={items} known={known} start={start} />
      {next ? (
        <LoadMore
          {...kitProps.loadMore}
          hasMore
          onLoadMore={loadMore}
          loading={loading}
          label={t("apps.install.more")}
        />
      ) : null}
      <ErrorLine text={error} />
    </section>
  )
}

/** The stores under the apps of the phone: which one, and what it has. */
export function Stores({
  sources,
  asked,
  q,
  onSource,
  known,
  start,
}: Marked & {
  sources: Query<CatalogueInfo[]>
  asked: string
  q: string
  onSource: (id: string) => void
}) {
  const list = sources.data ?? []
  const info = sourceOf(list, asked)
  const term = q.trim().slice(0, MAX_QUERY)
  if (!sources.data)
    return sources.error ? (
      <Callout tone="danger" role="alert" title={t("apps.install.noSources")}>
        {errorText(sources.error)}{" "}
        <Button size="sm" onClick={sources.reload}>
          {t("common.action.retry")}
        </Button>
      </Callout>
    ) : (
      <StoreResultList aria-busy>
        <StoreResultSkeleton />
        <StoreResultSkeleton />
      </StoreResultList>
    )
  if (!info) return null
  return (
    <>
      {list.length > 1 ? (
        <ChipGroup
          label={t("apps.install.where")}
          items={list.map((s) => ({ value: s.id, label: s.name }))}
          value={info.id}
          onValueChange={onSource}
        />
      ) : null}
      {term === "" ? <Recents /> : null}
      <Results
        key={`${info.id}:${term}`}
        source={info}
        q={term}
        known={known}
        start={start}
        onSourceRead={sources.reload}
      />
    </>
  )
}

export function sourceOf(list: readonly CatalogueInfo[], asked: string): CatalogueInfo | undefined {
  return list.find((s) => s.id === asked) ?? list.find((s) => s.id === firstSource(list))
}
