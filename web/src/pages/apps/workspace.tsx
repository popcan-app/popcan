import { AppTabs, AppUpdateLink, Button, Callout, Empty, LoadError, Skeleton } from "@popcan/ui"
import { appsJobs, devicesPackagesList, type AppOverview, type AppRow } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { useReadAt } from "../../lib/read-at"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { ItemHead } from "../../shell/item-head"
import {
  appPath,
  failText,
  lastFailure,
  LIST_PATH,
  mainHolder,
  packageRow,
  phoneTrouble,
  stateOf,
  TABS,
  type Tab,
} from "../apps-model"
import { ReadBefore } from "../phone/read-before"
import { AboutTab } from "./about"
import { HistoryTab } from "./history"
import { lookOf } from "./look"
import { NowTab, type Draft } from "./now"
import { Page, PhoneNotice, useReloadOn } from "./parts"
import { PermissionsTab } from "./permissions"

const BARE_TABS: readonly Tab[] = TABS.filter((id) => id !== "now")

function Head({
  row,
  tab,
  icons,
  onBack,
  tabs = TABS,
}: {
  row: AppRow
  tab: Tab
  icons: boolean
  onBack: () => void
  tabs?: readonly Tab[]
}) {
  const look = lookOf(row, icons)
  return (
    <ItemHead
      title={look.name}
      app={{ iconSrc: look.iconSrc, paint: look.paint }}
      state={stateOf(row)}
      onBack={onBack}
      update={
        row.update ? (
          <AppUpdateLink
            label={t("apps.update.link", { version: row.update.versionName || String(row.update.versionCode) })}
            href={appPath(row.app, "app")}
          />
        ) : undefined
      }
      tabs={
        <AppTabs
          label={look.name}
          tabs={tabs.map((id) => ({ id, label: t(`apps.tab.${id}`), href: appPath(row.app, id) }))}
          value={tab}
        />
      }
    />
  )
}

/** A package that the list leaves out because it has no icon. */
function Bare({
  app,
  tab,
  reload,
  onBack,
  overview,
}: {
  app: string
  tab: Tab
  reload: () => void
  onBack: () => void
  overview: AppOverview
}) {
  const live = phoneTrouble(overview.phone) === undefined
  const packages = useQuery(`apps:package:${live}`, () => (live ? devicesPackagesList() : Promise.resolve([])))
  useReloadOn(overview, packages.reload)
  const old = useReadAt("/api/v1/device/packages") !== undefined
  const found = packages.data?.find((p) => p.package === app)
  const again = () => {
    packages.reload()
    reload()
  }
  if (!found)
    return (
      <>
        <ItemHead title={app} onBack={onBack} />
        <Page>
          <PhoneNotice phone={overview.phone} reload={reload} />
          {live && <ReadBefore what="packages" />}
          {packages.data ? (
            <Gone app={app} stamp={overview} sure={live && !old} />
          ) : packages.error ? (
            <LoadError {...kitProps.loadError} onRetry={packages.reload} />
          ) : (
            <Skeleton className="h-96 w-full rounded-xl" />
          )}
        </Page>
      </>
    )
  const shown = tab === "now" ? "app" : tab
  const props = {
    row: packageRow(found),
    phone: overview.phone,
    main: mainHolder(overview.apps),
    bare: true,
    copies: 0,
    stamp: packages.data,
    reload: again,
  }
  return (
    <>
      <Head row={props.row} tab={shown} icons={false} tabs={BARE_TABS} onBack={onBack} />
      {shown === "permissions" ? <PermissionsTab {...props} /> : null}
      {shown === "history" ? <HistoryTab {...props} /> : null}
      {shown === "app" ? <AboutTab {...props} /> : null}
    </>
  )
}

/** An app that is not on the phone: its install may still begin, or may have failed. */
function Gone({ app, stamp, sure }: { app: string; stamp: unknown; sure: boolean }) {
  const now = useNow(60_000)
  const jobs = useQuery("apps:jobs", () => appsJobs())
  useReloadOn(stamp, jobs.reload)
  if (!jobs.data && !jobs.error) return <Skeleton className="h-96 w-full rounded-xl" />
  if (jobs.data?.active.some((j) => j.app === app)) return <Skeleton className="h-96 w-full rounded-xl" />
  const failed = lastFailure(jobs.data, app, now)
  if (!failed && !sure) return null
  return (
    <Empty title={t("apps.gone.title")} description={failed ? failText(failed.reason) : t("apps.gone.text")}>
      <Button onClick={() => navigate(LIST_PATH)}>{t("apps.gone.back")}</Button>
    </Empty>
  )
}

export function Workspace({
  overview,
  error,
  row,
  app,
  tab,
  reload,
  onBack,
  draft,
}: {
  overview: AppOverview | undefined
  error: boolean
  row: AppRow | undefined
  app: string
  tab: Tab
  reload: () => void
  onBack: () => void
  draft: Draft
}) {
  if (overview && !row)
    return <Bare key={app} app={app} tab={tab} reload={reload} onBack={onBack} overview={overview} />
  if (!overview || !row) {
    return (
      <>
        <ItemHead title={app} onBack={onBack} />
        <Page>
          {error ? (
            <Callout tone="danger" role="alert" title={t("apps.load.title")}>
              {t("apps.load.text")}
              <Button size="sm" className="mt-2" onClick={reload}>
                {t("common.action.retry")}
              </Button>
            </Callout>
          ) : (
            <Skeleton className="h-96 w-full rounded-xl" />
          )}
        </Page>
      </>
    )
  }
  const here = overview.apps.some((a) => a.app === row.app)
  const shown = here ? tab : "now"
  const props = {
    row,
    phone: overview.phone,
    main: mainHolder(overview.apps),
    copies: overview.apps.filter((a) => a.package === row.package).length,
    stamp: overview,
    reload,
  }
  return (
    <>
      <Head row={row} tab={shown} icons={here && phoneTrouble(overview.phone) === undefined} onBack={onBack} />
      {shown === "now" ? <NowTab key={app} {...props} draft={draft} /> : null}
      {shown === "permissions" ? <PermissionsTab key={app} {...props} /> : null}
      {shown === "history" ? <HistoryTab key={app} {...props} /> : null}
      {shown === "app" ? <AboutTab key={app} {...props} /> : null}
    </>
  )
}
