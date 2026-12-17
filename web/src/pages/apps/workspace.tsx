import { AppHeader, AppTabs, AppUpdateLink, Button, Callout, Empty, Skeleton } from "@popcan/ui"
import type { AppOverview, AppRow } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { navigate } from "../../lib/router"
import { appPath, LIST_PATH, mainHeld, phoneTrouble, stateOf, TABS, type Tab } from "../apps-model"
import { AboutTab } from "./about"
import { HistoryTab } from "./history"
import { lookOf } from "./look"
import { NowTab, type Draft } from "./now"
import { Page } from "./parts"
import { PermissionsTab } from "./permissions"

const back = { onClick: () => navigate(LIST_PATH) }

function Head({ row, tab, icons }: { row: AppRow; tab: Tab; icons: boolean }) {
  const look = lookOf(row, icons)
  return (
    <AppHeader
      {...kitProps.appHeader}
      title={look.name}
      app={{ iconSrc: look.iconSrc, paint: look.paint }}
      state={stateOf(row)}
      back={back}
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
          tabs={TABS.map((id) => ({ id, label: t(`apps.tab.${id}`), href: appPath(row.app, id) }))}
          value={tab}
        />
      }
    />
  )
}

export function Workspace({
  overview,
  error,
  row,
  app,
  tab,
  reload,
  draft,
}: {
  overview: AppOverview | undefined
  error: boolean
  row: AppRow | undefined
  app: string
  tab: Tab
  reload: () => void
  draft: Draft
}) {
  if (!overview || !row) {
    return (
      <>
        <AppHeader {...kitProps.appHeader} title={app} back={back} />
        <Page>
          {overview ? (
            <Empty title={t("apps.gone.title")} description={t("apps.gone.text")}>
              <Button onClick={() => navigate(LIST_PATH)}>{t("apps.gone.back")}</Button>
            </Empty>
          ) : error ? (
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
  const props = { row, phone: overview.phone, held: mainHeld(overview.apps), stamp: overview, reload }
  return (
    <>
      <Head row={row} tab={shown} icons={here && phoneTrouble(overview.phone) === undefined} />
      {shown === "now" ? <NowTab key={app} {...props} draft={draft} /> : null}
      {shown === "permissions" ? <PermissionsTab key={app} {...props} /> : null}
      {shown === "history" ? <HistoryTab key={app} {...props} /> : null}
      {shown === "app" ? <AboutTab key={app} {...props} /> : null}
    </>
  )
}
