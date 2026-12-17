import {
  AppHeader,
  Button,
  Callout,
  Empty,
  LoadMore,
  Skeleton,
  StoreResult,
  StoreResultList,
  StoreResultSkeleton,
  StoreSearch,
  type AppSource,
  type StoreResultStatus,
} from "@popcan/ui"
import { useEffect, useEffectEvent, useState } from "react"
import {
  appsStoreSearch,
  appsStoreSources,
  type AppOverview,
  type AppRow,
  type CatalogueInfo,
  type StoreEntry,
  type StorePage as Found,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { allRows, appPath, errorText, jobShare, LIST_PATH, phoneTrouble } from "../apps-model"
import {
  canRetry,
  FILE_SOURCE,
  firstSource,
  installPath,
  offered,
  pictureUrl,
  recents,
  storePath,
  unavailableText,
} from "../store-model"
import { AppFileInstall } from "./file"
import { ErrorLine, Page, PhoneNotice, Title, useGoOn, useReloadOn } from "./parts"

const TYPING_MS = 400
const READING_MS = 4_000
const MAX_QUERY = 200
const toList = { onClick: () => navigate(LIST_PATH) }

function statusOf(row: AppRow | undefined): StoreResultStatus | undefined {
  if (!row) return undefined
  if (row.job) return { kind: "installing", progress: jobShare(row.job) }
  return { kind: row.update ? "update" : "installed" }
}

function Entries({ items, rows }: { items: readonly StoreEntry[]; rows: readonly AppRow[] }) {
  return (
    <StoreResultList>
      {items.map((e) => (
        <StoreResult
          {...kitProps.storeResult}
          key={`${e.source}/${e.id}`}
          name={e.name || e.package}
          iconSrc={pictureUrl(e.icon.ref)}
          summary={e.summary}
          rating={e.rating}
          size={e.size ? bytes(e.size) : undefined}
          licence={e.license}
          status={statusOf(rows.find((r) => r.user === 0 && r.package === e.package))}
          href={storePath(e.source, e.id)}
        />
      ))}
    </StoreResultList>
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
  rows,
  onSourceRead,
}: {
  source: CatalogueInfo
  q: string
  rows: readonly AppRow[]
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
    const id = setInterval(again, READING_MS)
    return () => clearInterval(id)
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
  if (reason) {
    const text = unavailableText(reason, source.name)
    return (
      <Callout
        tone={reason === "unreachable" || reason === "broken" ? "danger" : "neutral"}
        role={reason === "unreachable" || reason === "broken" ? "alert" : "status"}
        title={text.title}
      >
        {text.text}{" "}
        {canRetry(reason) ? (
          <Button size="sm" onClick={first.reload}>
            {t("common.action.retry")}
          </Button>
        ) : null}
        {reason === "phone-off" ? (
          <Button size="sm" onClick={() => navigate("/apps/phone")}>
            {t("apps.phone.title")}
          </Button>
        ) : null}
      </Callout>
    )
  }
  const seen = new Set<string>()
  const items = [...data.items, ...(more?.items ?? [])].filter((e) => !seen.has(e.id) && seen.add(e.id))
  if (items.length === 0)
    return q === "" ? null : (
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
      <Entries items={items} rows={rows} />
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

const BUILT_IN: Readonly<Record<string, AppSource>> = { play: "google-play", fdroid: "f-droid" }
const kitId = (id: string) => BUILT_IN[id] ?? id
const ownId = (id: string) => Object.keys(BUILT_IN).find((k) => BUILT_IN[k] === id) ?? id

export function InstallPage({
  overview,
  source: asked,
  q,
  reload,
}: {
  overview: AppOverview | undefined
  source: string
  q: string
  reload: () => void
}) {
  const goOn = useGoOn()
  const sources = useQuery("apps:store:sources", () => appsStoreSources())
  useReloadOn(overview?.phone.state, sources.reload)
  const [text, setText] = useState(q)
  const [seen, setSeen] = useState(q)
  if (seen !== q) {
    setSeen(q)
    if (text.trim() !== q.trim()) setText(q)
  }
  const list = offered(sources.data ?? [], asked)
  const source =
    asked === FILE_SOURCE || list.some((s) => s.id === asked) ? asked : sources.data ? firstSource(list) : ""
  const info = list.find((s) => s.id === source)
  const live = overview && phoneTrouble(overview.phone) === undefined
  const apply = useEffectEvent((next: string) => {
    if (next.trim() !== q.trim()) navigate(installPath(asked, next.trim()), true)
  })
  useEffect(() => {
    const id = setTimeout(() => apply(text), TYPING_MS)
    return () => clearTimeout(id)
  }, [text])
  const term = q.trim().slice(0, MAX_QUERY)
  return (
    <>
      <AppHeader {...kitProps.appHeader} title={t("apps.install.title")} back={toList} />
      <Page>
        {sources.data || sources.error ? (
          <StoreSearch
            {...kitProps.storeSearch}
            source={kitId(source || FILE_SOURCE)}
            onSourceChange={(next) => navigate(installPath(ownId(next), text.trim()), true)}
            sources={[...list.map((s) => BUILT_IN[s.id] ?? { id: s.id, name: s.name }), FILE_SOURCE]}
            query={text}
            onQueryChange={(next) => setText(next.slice(0, MAX_QUERY))}
            onSubmit={(next) => navigate(installPath(asked, next.trim()), true)}
          />
        ) : (
          <Skeleton className="h-10 w-full rounded-lg" />
        )}
        {sources.error && !sources.data ? (
          <Callout tone="danger" role="alert" title={t("apps.install.noSources")}>
            {errorText(sources.error)}{" "}
            <Button size="sm" onClick={sources.reload}>
              {t("common.action.retry")}
            </Button>
          </Callout>
        ) : null}
        {source === FILE_SOURCE || (sources.error && !sources.data) ? (
          <>
            {overview ? (
              <PhoneNotice phone={overview.phone} text={t("apps.install.fileNeedsPhone")} reload={reload} />
            ) : null}
            <AppFileInstall
              disabledReason={live ? undefined : t("apps.phone.notReady")}
              onInstalling={(app) => {
                reload()
                goOn(appPath(app))
              }}
            />
          </>
        ) : info ? (
          <>
            {term === "" ? <Recents /> : null}
            <Results
              key={`${info.id}:${term}`}
              source={info}
              q={term}
              rows={overview ? allRows(overview) : []}
              onSourceRead={sources.reload}
            />
          </>
        ) : null}
      </Page>
    </>
  )
}
