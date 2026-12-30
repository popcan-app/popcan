import { Empty, LoadError } from "@popcan/ui"
import { useState, type ReactNode } from "react"
import { serverAppsGet, serverAppsList } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import type { Settings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { useServerEvents } from "../../lib/widget-events"
import { PageShell, type HeaderTabs } from "../../shell/page-shell"
import { LIST_PATH } from "../apps-model"
import { Act } from "../settings/quiet"
import { AppHome, AppPart } from "./app"
import { Area } from "./area"
import { Column, JOBS_EVENTS_PATH } from "./bits"
import { Flow } from "./flow"
import { FramedApp } from "./framed"
import { ServerAppsList } from "./list"
import { works } from "./model"
import { OfferPage } from "./offer"
import { ADD_PATH, AREA_PATH, SERVER_PATH, serverAppPath, type Part, type ServerView } from "./paths"
import { SharedFolders } from "./shared"
import { Shelf } from "./shelf"

const SLOW = 30_000
const FAST = 2_000
const NEW = { compose: "" }

export const placesTabs = (value: "phone" | "server"): HeaderTabs => ({
  label: t("serverapps.tabs.label"),
  value,
  onChange: (id) => navigate(id === "server" ? SERVER_PATH : LIST_PATH),
  items: [
    { id: "phone", label: t("serverapps.tabs.phone") },
    { id: "server", label: t("serverapps.tabs.server") },
  ],
})

function Page({
  pageKey,
  title,
  back,
  unnamed,
  children,
}: {
  pageKey: string
  title: string
  back: string
  unnamed?: boolean
  children: ReactNode
}) {
  return (
    <PageShell
      section="apps"
      pageKey={pageKey}
      title={title}
      unnamed={unnamed}
      onBack={() => navigate(back)}
      backLabel={t("common.action.back")}
    >
      <Column>{children}</Column>
    </PageShell>
  )
}

function ListPage() {
  const q = useQuery("server-apps", () => serverAppsList(), SLOW)
  useServerEvents(JOBS_EVENTS_PATH, q.reload)
  return (
    <PageShell
      section="apps"
      pageKey="server"
      tabs={placesTabs("server")}
      menu={[{ id: "settings", label: t("serverapps.list.settings"), onSelect: () => navigate(AREA_PATH) }]}
      status={q.data ? t("serverapps.list.status", { count: q.data.length }) : undefined}
    >
      <Column>
        <Loaded q={q}>{(apps) => <ServerAppsList apps={apps} reload={q.reload} />}</Loaded>
      </Column>
    </PageShell>
  )
}

const TITLES = {
  change: "serverapps.asks.look",
  settings: "serverapps.app.settings",
  log: "serverapps.app.log",
  file: "serverapps.app.file",
  copies: "serverapps.copies.row",
  versions: "serverapps.version.row",
  move: "serverapps.move.row",
  open: "serverapps.action.open",
} as const

function AppPage({ app, part }: { app: string; part: Part | undefined }) {
  const [busy, setBusy] = useState(false)
  const q = useQuery(`server-app:${app}`, () => serverAppsGet({ app }), busy ? FAST : SLOW)
  useServerEvents(JOBS_EVENTS_PATH, q.reload)
  const working = works(q.data?.job)
  if (busy !== working) setBusy(working)
  const name = q.data?.title || app
  const gone = q.error instanceof ApiError && q.error.status === 404
  const body = () => {
    if (gone)
      return (
        <Empty
          title={t("serverapps.app.gone")}
          action={<Act onClick={() => navigate(SERVER_PATH)}>{t("serverapps.app.goneBack")}</Act>}
        />
      )
    if (!q.data && q.error) return <LoadError {...kitProps.loadError} onRetry={q.reload} />
    return (
      <Loaded q={q}>
        {(detail) =>
          part ? (
            <AppPart key={part} detail={detail} part={part} reload={q.reload} />
          ) : (
            <AppHome detail={detail} reload={q.reload} />
          )
        }
      </Loaded>
    )
  }
  if (part === "open" && q.data)
    return (
      <PageShell
        section="apps"
        pageKey={`server:${app}:open`}
        title={name}
        onBack={() => navigate(serverAppPath(app))}
        backLabel={t("common.action.back")}
      >
        <FramedApp detail={q.data} />
      </PageShell>
    )
  return (
    <Page
      pageKey={`server:${app}:${part ?? ""}`}
      title={part ? t(TITLES[part]) : name}
      unnamed={!part && !q.data && !gone}
      back={part ? serverAppPath(app) : SERVER_PATH}
    >
      {body()}
    </Page>
  )
}

/** The apps on the server: other makers' programs beside the phone. */
export function ServerApps({ view, settings }: { view: ServerView; settings: Settings }) {
  switch (view.kind) {
    case "list":
      return <ListPage />
    case "add":
      return (
        <Page pageKey="server-add" title={t("serverapps.add.title")} back={SERVER_PATH}>
          <Shelf />
        </Page>
      )
    case "offer":
      return (
        <Page pageKey={`server-add:${view.app}`} title={t("serverapps.add.title")} back={ADD_PATH}>
          <OfferPage key={view.app} app={view.app} />
        </Page>
      )
    case "file":
      return (
        <Page pageKey="server-file" title={t("serverapps.own.title")} back={ADD_PATH}>
          <Flow first={NEW} at="file" />
        </Page>
      )
    case "area":
      return (
        <Page pageKey="server-settings" title={t("serverapps.area.title")} back={SERVER_PATH}>
          <Area s={settings} />
        </Page>
      )
    case "shared":
      return (
        <Page pageKey="server-shared" title={t("serverapps.shared.title")} back={SERVER_PATH}>
          <SharedFolders />
        </Page>
      )
    default:
      return <AppPage key={view.app} app={view.app} part={view.part} />
  }
}
