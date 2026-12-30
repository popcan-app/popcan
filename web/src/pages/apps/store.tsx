import {
  Button,
  Callout,
  Empty,
  KeyValueGrid,
  Panel,
  RatingSummary,
  ReleaseNotes,
  RequestedPermissions,
  ReviewList,
  ScreenshotStrip,
  SignerNote,
  Skeleton,
  StoreFacts,
  StoreHeader,
  StoreHeaderSkeleton,
  StoreLinks,
  StoreNotes,
  StoreText,
  StoreVersionList,
  Tag,
} from "@popcan/ui"
import { useEffect, useEffectEvent, useRef, useState, type SyntheticEvent } from "react"
import {
  appsJobs,
  appsJobsCancel,
  appsStoreApp,
  appsStoreInstall,
  appsStoreReviews,
  appsStoreSources,
  type AppOverview,
  type CatalogueInfo,
  type StoreApp,
  type StoreReviews,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { shortDate } from "../../lib/format"
import { pollWhileShown } from "../../lib/page-visible"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { ItemHead } from "../../shell/item-head"
import { askedGroups, canCancel, errorText, isGone, LIST_PATH, phoneTrouble, troubleText } from "../apps-model"
import {
  dataRows,
  jobOf,
  MAIN,
  onMain,
  openPath,
  otherSigner,
  pictureUrl,
  ratingBars,
  remember,
  storeContent,
  storeFacts,
  storeLinks,
  storeNotes,
  storeState,
  storeVersions,
  suggested,
  updateUsers,
} from "../store-model"
import { MadeByOthers } from "../packs/made"
import { BeforeItStarts, chosenLevels, saveAgents, useStartChoices } from "./before"
import { ErrorLine, useAct } from "../../lib/act"
import { JobsFailed, Page, StoreTrouble, Title, useReloadOn } from "./parts"
import { Target, useTargets } from "./target"

const READING_MS = 4_000
const JOB_MS = 60_000
const ACTIVE_JOB_MS = 3_000

function Reviews({ app }: { app: StoreApp }) {
  const first = useQuery(`apps:reviews:${app.source}:${app.id}`, () =>
    appsStoreReviews({ source: app.source, id: app.id }),
  )
  const [more, setMore] = useState<StoreReviews>()
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string>()
  const next = more ? more.next : first.data?.next
  const items = [...(first.data?.items ?? []), ...(more?.items ?? [])]
  const loadMore = () => {
    if (!next || loading) return
    setLoading(true)
    setError(undefined)
    appsStoreReviews({ source: app.source, id: app.id, page: next })
      .then((p) => setMore((m) => ({ ...p, items: [...(m?.items ?? []), ...p.items] })))
      .catch((e: unknown) => setError(errorText(e)))
      .finally(() => setLoading(false))
  }
  const average = app.ratings?.average ?? app.rating
  const ratings = storeFacts(app, undefined).ratings
  if (average === undefined && items.length === 0 && !first.loading) return null
  const problem = first.error ? errorText(first.error) : first.data?.unavailable
  return (
    <section className="grid min-w-0 gap-3" aria-busy={first.loading || undefined}>
      <Title>{t("apps.store.ratings")}</Title>
      {average === undefined ? null : (
        <RatingSummary
          {...kitProps.ratingSummary}
          starLabels={kitProps.starRating.labels}
          rating={average}
          ratings={ratings}
          bars={ratingBars(app)}
        />
      )}
      {first.data && items.length > 0 ? (
        <ReviewList
          textLabels={kitProps.storeText.labels}
          starLabels={kitProps.starRating.labels}
          reviews={items.map((r, i) => ({
            id: `${i}:${r.at ?? 0}:${r.author}`,
            author: r.author || t("apps.store.somebody"),
            rating: r.stars,
            date: r.at ? shortDate(r.at) : undefined,
            text: r.text ?? "",
            reply: r.reply ? { author: app.developer || app.name, text: r.reply } : undefined,
          }))}
          more={{ hasMore: next !== undefined, onLoadMore: loadMore, loading, label: t("apps.store.moreReviews") }}
        />
      ) : first.loading && !first.data ? (
        <Skeleton className="h-32 w-full rounded-xl" />
      ) : problem ? (
        <p className="text-sm text-muted-foreground">
          {t("apps.store.noReviewsNow")}{" "}
          <Button size="sm" onClick={first.reload}>
            {t("common.action.retry")}
          </Button>
        </p>
      ) : null}
      <ErrorLine text={error} />
    </section>
  )
}

function StoreBody({
  app,
  info,
  overview,
  reload,
}: {
  app: StoreApp
  info: CatalogueInfo | undefined
  overview: AppOverview | undefined
  reload: () => void
}) {
  const now = useNow(60_000)
  const [busyJob, setBusyJob] = useState(false)
  const jobs = useQuery("apps:jobs", () => appsJobs(), busyJob ? ACTIVE_JOB_MS : JOB_MS)
  useReloadOn(overview, jobs.reload)
  const job = jobOf(jobs.data, app.package)
  if (busyJob !== (job !== undefined)) setBusyJob(job !== undefined)
  useReloadOn(job?.id, reload)
  useReloadOn(overview?.apps.find((a) => a.app === app.package)?.versionCode, reload)
  const start = useStartChoices(app.package)
  const { busy, error, act } = useAct(() => {
    jobs.reload()
    reload()
  })
  const [version, setVersion] = useState<string>()
  const play = info?.kind === "play"
  const here = app.installed !== undefined
  const targets = useTargets(play && !onMain(app), app.installed?.users ?? [])
  const toProfile = targets.value !== MAIN
  const best = suggested(app)
  const state = storeState(app, jobs.data, now)
  const trouble = overview ? phoneTrouble(overview.phone) : undefined
  const add = (code?: number) => {
    setVersion(code === undefined ? undefined : String(code))
    act("install", async () => {
      if (!here) await saveAgents(app.package, start.choices)
      const users = await targets.users(app.name || app.package)
      const permissions = here || toProfile ? undefined : chosenLevels(start.choices)
      await appsStoreInstall({ source: app.source }, { id: app.id, versionCode: code, permissions, users })
    })
  }
  const update = (code?: number) => {
    setVersion(code === undefined ? undefined : String(code))
    act("install", () =>
      appsStoreInstall({ source: app.source }, { id: app.id, versionCode: code, users: updateUsers(app) }),
    )
  }
  const asks = best?.permissions ?? []
  const groups = askedGroups(asks)
  const links = storeLinks(app)
  const data = dataRows(app.dataSafety)
  const maker = app.developer || app.by.name || t("apps.store.itsMaker")
  const pending = busy === "install"
  const shown = pending && !job ? ({ kind: here ? "updating" : "installing", progress: null } as const) : state
  const fresh = !onMain(app) && !job && (state.kind === "not-installed" || state.kind === "failed")
  return (
    <>
      <StoreHeader
        {...kitProps.storeHeader}
        name={app.name || app.package}
        iconSrc={pictureUrl(app.icon.ref, "large")}
        maker={app.developer || app.by.name}
        summary={app.summary}
        meta={
          app.categories.length > 0 ? (
            <>
              {app.categories.slice(0, 4).map((c) => (
                <Tag key={c} size="sm">
                  {c}
                </Tag>
              ))}
            </>
          ) : undefined
        }
        install={shown}
        onInstall={() => add()}
        onUpdate={() => update()}
        onCancel={job && canCancel(job) ? () => act("cancel", () => appsJobsCancel({ job: job.id })) : undefined}
        openHref={openPath(app)}
      />
      <ErrorLine text={error} />
      <JobsFailed jobs={jobs} />
      {trouble && (fresh || state.kind === "update") ? (
        <Callout tone="neutral" title={troubleText(trouble).title}>
          {t("apps.store.waitsForPhone")}
        </Callout>
      ) : null}
      {job ? <p className="text-sm text-muted-foreground">{t("apps.job.leave")}</p> : null}
      <StoreFacts {...kitProps.storeFacts} facts={storeFacts(app, info?.kind)} />
      {app.screenshots.length > 0 ? (
        <ScreenshotStrip
          {...kitProps.screenshotStrip}
          shots={app.screenshots.flatMap((p, i) => {
            const src = pictureUrl(p.ref, "large")
            return src ? [{ id: String(i), src }] : []
          })}
        />
      ) : null}
      <div className="grid min-w-0 items-start gap-6 @5xl/phone-layout:grid-cols-[minmax(0,1.7fr)_minmax(0,1fr)]">
        <div className="grid min-w-0 gap-6">
          {app.whatsNew.length > 0 ? (
            <section className="grid min-w-0 gap-2">
              <Title>{best?.name ? t("apps.store.newIn", { version: best.name }) : t("apps.store.new")}</Title>
              <ReleaseNotes content={app.whatsNew.map((b) => b.text)} />
            </section>
          ) : null}
          {app.description.length > 0 ? (
            <section className="grid min-w-0 gap-2">
              <Title>{t("apps.store.about")}</Title>
              <StoreText {...kitProps.storeText} content={storeContent(app.description)} limit={600} />
            </section>
          ) : null}
          <MadeByOthers app={app.package} />
          {info?.reviews ? <Reviews app={app} /> : null}
          {info?.versions && app.versions.length > 0 ? (
            <section className="grid min-w-0 gap-2">
              <Title>{t("apps.store.versions")}</Title>
              <StoreVersionList
                {...kitProps.storeVersionList}
                versions={storeVersions(app)}
                installing={pending ? version : undefined}
                onInstall={job || !app.installable ? undefined : (code) => (here ? update : add)(Number(code))}
              />
            </section>
          ) : null}
        </div>
        <div className="grid min-w-0 gap-4">
          {fresh ? <Target targets={targets} disabled={pending} /> : null}
          {fresh && !here ? (
            <BeforeItStarts
              app={app.package}
              permissions={asks}
              choices={start.choices}
              onChange={start.onChange}
              disabled={pending}
              profile={toProfile}
            />
          ) : null}
          {play ? (
            app.dataSafety.length > 0 ? (
              <Panel as="section" padding="lg" className="gap-3">
                <Title>{t("apps.store.data.title")}</Title>
                <p className="text-sm text-muted-foreground">{t("apps.store.data.text")}</p>
                <KeyValueGrid layout="rows" items={data} />
              </Panel>
            ) : null
          ) : (
            <Panel as="section" padding="lg" className="gap-3">
              <Title>{t("apps.store.goodToKnow")}</Title>
              <StoreNotes {...kitProps.storeNotes} notes={storeNotes(app)} />
            </Panel>
          )}
          {!fresh && (groups.length > 0 || !play) ? (
            <Panel as="section" padding="lg" className="gap-3">
              <Title>{t("apps.store.asksFor")}</Title>
              <RequestedPermissions
                {...kitProps.requestedPermissions}
                permissions={groups.map((g) => ({
                  id: g,
                  label: t(`apps.permission.${g}`),
                  description: t(`apps.hint.${g}`),
                }))}
              />
            </Panel>
          ) : null}
          <StoreLinks {...kitProps.storeLinks} links={links} />
          <SignerNote
            {...kitProps.signerNote}
            maker={maker}
            state={otherSigner(app) ? "different" : here ? "checked" : "will-check"}
          />
        </div>
      </div>
    </>
  )
}

const PICTURES = "/api/v1/apps/pictures/"
const FRESH_MS = 60_000

/** Addresses of pictures end when the server starts again, so the page that has them is read once more. */
function useFreshPictures(reload: () => void) {
  const last = useRef(0)
  return (e: SyntheticEvent) => {
    const el = e.target
    if (!(el instanceof HTMLImageElement) || !el.src.includes(PICTURES) || Date.now() - last.current < FRESH_MS) return
    last.current = Date.now()
    reload()
  }
}

export function StorePage({
  source,
  id,
  overview,
  onBack,
  backLabel,
}: {
  source: string
  id: string
  overview: AppOverview | undefined
  onBack: () => void
  backLabel: string
}) {
  const sources = useQuery("apps:store:sources", () => appsStoreSources())
  const page = useQuery(`apps:store:${source}:${id}`, () => appsStoreApp({ source, id }))
  const onLost = useFreshPictures(page.reload)
  const info = sources.data?.find((s) => s.id === source) ?? sources.data?.find((s) => s.id === page.data?.app?.source)
  const name = info?.name ?? t("apps.store.title")
  const app = page.data?.app
  const reason = page.data?.unavailable
  const again = useEffectEvent(() => page.reload())
  useEffect(() => {
    if (reason !== "loading") return undefined
    return pollWhileShown(() => again(), READING_MS)
  }, [reason])
  useEffect(() => {
    if (app)
      remember({
        source: app.source,
        id: app.id,
        name: app.name || app.package,
        summary: app.summary,
        icon: app.icon.ref,
      })
  }, [app])
  let body
  if (app) {
    body = <StoreBody key={app.package} app={app} info={info} overview={overview} reload={page.reload} />
  } else if (reason) {
    body = <StoreTrouble reason={reason} name={name} reload={page.reload} />
  } else if (page.error && isGone(page.error)) {
    body = (
      <Empty title={t("apps.store.gone")} description={t("apps.store.goneText")}>
        <Button onClick={() => navigate(LIST_PATH)}>{t("apps.store.back")}</Button>
      </Empty>
    )
  } else if (page.error) {
    body = (
      <Callout tone="danger" role="alert" title={t("apps.source.unreachable", { name })}>
        {errorText(page.error)}{" "}
        <Button size="sm" onClick={page.reload}>
          {t("common.action.retry")}
        </Button>
      </Callout>
    )
  } else {
    body = (
      <div aria-busy className="grid min-w-0 gap-6">
        <StoreHeaderSkeleton />
        <ScreenshotStrip {...kitProps.screenshotStrip} shots={[]} loading />
      </div>
    )
  }
  return (
    <>
      <ItemHead title={name} onBack={onBack} backLabel={backLabel} />
      <div className="min-w-0" onErrorCapture={onLost}>
        <Page>{body}</Page>
      </div>
    </>
  )
}
