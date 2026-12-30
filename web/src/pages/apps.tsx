import { LoadError } from "@popcan/ui"
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type UIEvent } from "react"
import { appsOverview } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { followLink, navigate, useLocation } from "../lib/router"
import { useSettings } from "../lib/settings"
import { useQuery } from "../lib/use-query"
import { APPS_EVENTS_PATH, useServerEvents } from "../lib/widget-events"
import { ItemPlaceProvider, useItemPlace } from "../shell/item-head"
import { PageShell } from "../shell/page-shell"
import { allRows, appPath, LIST_PATH, listPath, viewOf, type AppsView, type Filter } from "./apps-model"
import { AddMenu } from "./apps/add"
import { AppsList } from "./apps/list"
import type { Draft } from "./apps/now"
import { StorePage } from "./apps/store"
import { UploadPage } from "./apps/upload"
import { Workspace } from "./apps/workspace"
import { Packs } from "./packs"
import { NoticeDialog } from "./packs/notice"
import { packsViewOf } from "./packs/paths"
import { placesTabs, ServerApps } from "./server-apps"
import { serverViewOf } from "./server-apps/paths"
import { ENABLED } from "./server-apps/switch"
import { searchPath, storePath } from "./store-model"

const SAFETY_MS = 60_000

function placeOf(view: AppsView): string {
  if (view.kind === "app") return appPath(view.app, view.tab)
  return view.kind === "list" ? listPath(view.show) : pageOf(view)
}

function pageOf(view: AppsView): string {
  if (view.kind === "app") return appPath(view.app)
  return view.kind === "store" ? storePath(view.source, view.id) : view.kind
}

/** Scrolls and moves the focus with the address: to the name of a page, and back to where the list was left. */
function usePlace(place: string, view: AppsView) {
  const ref = useRef<HTMLDivElement>(null)
  const scrolled = useRef(new Map<string, number>())
  const page = pageOf(view)
  const last = useRef(page)
  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    el.scrollTo(0, scrolled.current.get(place) ?? 0)
    const from = last.current
    last.current = page
    if (from === page) return
    const heading = el.querySelector<HTMLElement>('[data-slot="app-header-title"] h1')
    if (heading) heading.tabIndex = -1
    const left = [...el.querySelectorAll<HTMLElement>("a[href]")].find(
      (a) => a.getAttribute("href") === from && !a.closest("[hidden]"),
    )
    const target = heading ?? left ?? el
    target.focus({ preventScroll: true })
    if (target === left) left.scrollIntoView({ block: "nearest" })
  }, [place, page])
  const onScroll = (e: UIEvent<HTMLElement>) => {
    if (view.kind === "list" && e.target === e.currentTarget) scrolled.current.set(place, e.currentTarget.scrollTop)
  }
  return { ref, onScroll }
}

function AppsPanel({
  view,
  draft,
  list,
  before,
  filter,
  onFilter,
  places,
}: {
  view: AppsView
  draft: Draft
  list: string
  before: string
  filter: Filter
  onFilter: (filter: Filter) => void
  /** There are apps on the server too */
  places: boolean
}) {
  const overview = useQuery("apps:overview", () => appsOverview(), SAFETY_MS)
  useServerEvents(APPS_EVENTS_PATH, overview.reload)
  const data = overview.data
  const failed = overview.error !== undefined
  const rows = useMemo(() => (data ? allRows(data) : []), [data])
  const place = placeOf(view)
  const root = usePlace(place, view)
  const item = useItemPlace()
  const [added, setAdded] = useState(0)
  const shown = view.kind === "list" ? view : viewOf(list)
  const [listed, setListed] = useState(view.kind === "list")
  if (view.kind === "list" && !listed) setListed(true)
  let detail
  switch (view.kind) {
    case "app":
      detail = (
        <Workspace
          overview={data}
          error={failed}
          row={rows.find((r) => r.app === view.app)}
          app={view.app}
          tab={view.tab}
          reload={overview.reload}
          onBack={() => navigate(list)}
          draft={draft}
        />
      )
      break
    case "file":
      detail = <UploadPage overview={data} reload={overview.reload} onBack={() => navigate(list)} />
      break
    case "store":
      detail = (
        <StorePage
          key={`${view.source}/${view.id}`}
          source={view.source}
          id={view.id}
          overview={data}
          onBack={() => navigate(before)}
          backLabel={t(viewOf(before).kind === "app" ? "apps.store.backToApp" : "apps.store.back")}
        />
      )
      break
  }
  return (
    <PageShell
      section="apps"
      inside={item.inside}
      tabs={places && view.kind === "list" ? placesTabs("phone") : undefined}
      actions={view.kind === "list" ? <AddMenu onSourceAdded={() => setAdded((n) => n + 1)} /> : undefined}
      status={data ? t("apps.page.status", { apps: data.apps.length, updates: data.updates }) : undefined}
    >
      <div
        ref={root.ref}
        tabIndex={-1}
        className="@container/phone-layout relative outline-hidden size-full min-h-0 min-w-0 overflow-auto bg-surface [scrollbar-width:thin]"
        onClick={followLink}
        onScroll={root.onScroll}
      >
        {listed && shown.kind === "list" ? (
          <div hidden={view.kind !== "list"}>
            <AppsList
              overview={data}
              failed={failed}
              here={view.kind === "list"}
              show={shown.show}
              source={shown.source}
              q={shown.q}
              filter={filter}
              onFilter={onFilter}
              reload={overview.reload}
              added={added}
            />
          </div>
        ) : null}
        <ItemPlaceProvider value={item.place}>{detail}</ItemPlaceProvider>
      </div>
    </PageShell>
  )
}

export default function AppsPage() {
  return (
    <>
      <Pages />
      <NoticeDialog />
    </>
  )
}

function Pages() {
  const location = useLocation()
  const settings = useSettings()
  const on = settings.get(ENABLED) === "true"
  const packs = packsViewOf(location)
  const server = packs ? undefined : serverViewOf(location)
  const nowhere = server !== undefined && settings.ready && !on
  useEffect(() => {
    if (nowhere) navigate(LIST_PATH, true)
  }, [nowhere])
  if (packs) return <Packs view={packs} servers={on} />
  if (server && !settings.ready && settings.error)
    return <LoadError {...kitProps.loadError} onRetry={settings.reload} />
  if (server && !nowhere) return on ? <ServerApps view={server} settings={settings} /> : null
  return <PhoneApps location={nowhere ? LIST_PATH : location} places={on} />
}

function PhoneApps({ location, places }: { location: string; places: boolean }) {
  const view = viewOf(location)
  const app = view.kind === "app" ? view.app : ""
  const [drafts, setDrafts] = useState<Readonly<Record<string, string>>>({})
  const [list, setList] = useState(LIST_PATH)
  const [filter, setFilter] = useState<Filter>("yours")
  const [before, setBefore] = useState(LIST_PATH)
  const here = view.kind === "list" ? searchPath(view.show, view.source, view.q) : list
  if (list !== here) setList(here)
  const back = view.kind === "app" ? appPath(view.app, view.tab) : view.kind === "store" ? before : here
  if (before !== back) setBefore(back)
  return (
    <AppsPanel
      view={view}
      list={here}
      before={before}
      filter={filter}
      onFilter={setFilter}
      places={places}
      draft={{ text: drafts[app] ?? "", onChange: (text) => setDrafts((d) => ({ ...d, [app]: text })) }}
    />
  )
}
