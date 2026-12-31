import { LoadError } from "@popcan/ui"
import { useState, type ReactNode } from "react"
import { serverAppsGet, serverAppsList, serverShelfList, serverShelfMore } from "../../api/api.gen"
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
import { SOURCES_PATH } from "../packs/paths"
import { AppHome, AppPart } from "./app"
import { Area } from "./area"
import { GoneApp, useAwayPage } from "./away"
import { Column, JOBS_EVENTS_PATH } from "./bits"
import { Flow } from "./flow"
import type { Uses } from "./include-model"
import { ServerAppsList } from "./list"
import { works } from "./model"
import { OfferPage } from "./offer"
import { Opened } from "./opened"
import { AREA_PATH, FILE_PATH, MINE_PATH, SERVER_PATH, serverAppPath, type Part, type ServerView } from "./paths"
import { useServerNames } from "./servers"
import { SharedFolders } from "./shared"
import { Shop } from "./shop"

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
  width,
  bare,
  children,
}: {
  pageKey: string
  title: string
  back: string
  unnamed?: boolean
  width?: "text" | "page"
  /** It takes the whole place under the header, as the editor does */
  bare?: boolean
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
      {bare ? children : <Column width={width}>{children}</Column>}
    </PageShell>
  )
}

/** The shop and what is installed: two views of one list, which look again sooner while something is at work. */
function ListPage({ view }: { view: Extract<ServerView, { kind: "shop" | "mine" }> }) {
  const [busy, setBusy] = useState(false)
  const q = useQuery("server-apps", () => serverAppsList(), busy ? FAST : SLOW)
  const shop = view.kind === "shop"
  const shelf = useQuery("server-shelf", () => serverShelfList(), SLOW)
  const more = useQuery("server-shelf-more", () => serverShelfMore())
  const { several } = useServerNames()
  useServerEvents(JOBS_EVENTS_PATH, q.reload)
  const working = q.data?.some((a) => works(a.job)) ?? false
  if (busy !== working) setBusy(working)
  return (
    <PageShell
      section="apps"
      pageKey={view.kind}
      tabs={placesTabs("server")}
      menu={[
        { id: "packs", label: t("packs.sources.title"), onSelect: () => navigate(SOURCES_PATH) },
        { id: "own", label: t("serverapps.own.title"), onSelect: () => navigate(FILE_PATH) },
        { id: "settings", label: t("serverapps.list.settings"), onSelect: () => navigate(AREA_PATH) },
      ]}
    >
      <Column width={shop ? "shop" : "text"}>
        <Loaded q={q}>
          {(apps) =>
            view.kind === "shop" ? (
              <Shop
                apps={apps}
                shelf={shelf}
                more={more}
                query={view.query}
                of={view.of}
                several={several}
                onChanged={q.reload}
              />
            ) : (
              <ServerAppsList apps={apps} reload={q.reload} />
            )
          }
        </Loaded>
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
  history: "serverapps.history.title",
  data: "serverapps.data.title",
  include: "serverapps.include.here",
} as const

function AppPage({ app, part, uses }: { app: string; part: Part | undefined; uses?: Uses }) {
  const [busy, setBusy] = useState(false)
  const q = useQuery(`server-app:${app}`, () => serverAppsGet({ app }), busy ? FAST : SLOW)
  useServerEvents(JOBS_EVENTS_PATH, q.reload)
  const working = works(q.data?.job)
  if (busy !== working) setBusy(working)
  const name = q.data?.title || app
  const gone = q.error instanceof ApiError && q.error.status === 404
  const body = () => {
    if (gone) return <GoneApp app={app} />
    if (!q.data && q.error) return <LoadError {...kitProps.loadError} onRetry={q.reload} />
    return (
      <Loaded q={q}>
        {(detail) =>
          part ? (
            <AppPart key={part} detail={detail} part={part} uses={uses} reload={q.reload} />
          ) : (
            <AppHome detail={detail} reload={q.reload} />
          )
        }
      </Loaded>
    )
  }
  if (part === "open" && q.data) return <Opened detail={q.data} />
  return (
    <Page
      pageKey={`server:${app}:${part ?? ""}`}
      title={part ? t(TITLES[part]) : name}
      unnamed={!part && !q.data && !gone}
      back={part ? serverAppPath(app) : MINE_PATH}
      width={part ? "text" : "page"}
      bare={part === "file" && q.data !== undefined}
    >
      {body()}
    </Page>
  )
}

function AwayPage({ id }: { id: string }) {
  const { title, body } = useAwayPage(id)
  return (
    <Page pageKey={`server-away:${id}`} title={title ?? t("serverapps.list.away")} back={MINE_PATH} width="page">
      {body}
    </Page>
  )
}

/** The apps on the server: other makers' programs beside the phone. */
export function ServerApps({ view, settings }: { view: ServerView; settings: Settings }) {
  switch (view.kind) {
    case "shop":
    case "mine":
      return <ListPage view={view} />
    case "offer":
      return (
        <Page
          pageKey={`server-shop:${view.checked}:${view.app}`}
          title={t("serverapps.add.title")}
          back={SERVER_PATH}
          width="page"
        >
          <OfferPage key={`${view.checked}:${view.app}`} app={view.app} checked={view.checked} />
        </Page>
      )
    case "file":
      return (
        <Page pageKey="server-file" title={t("serverapps.own.title")} back={SERVER_PATH} bare>
          <Flow first={NEW} at="file" />
        </Page>
      )
    case "area":
      return (
        <Page pageKey="server-settings" title={t("serverapps.area.title")} back={SERVER_PATH}>
          <Area s={settings} />
        </Page>
      )
    case "away":
      return <AwayPage key={view.id} id={view.id} />
    case "shared":
      return (
        <Page pageKey="server-shared" title={t("serverapps.shared.title")} back={SERVER_PATH}>
          <SharedFolders />
        </Page>
      )
    default:
      return <AppPage key={view.app} app={view.app} part={view.part} uses={view.uses} />
  }
}
