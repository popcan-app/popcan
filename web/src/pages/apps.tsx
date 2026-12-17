import { AppListSkeleton, PhoneLayout } from "@popcan/ui"
import { useEffect, useMemo, useState } from "react"
import { appsOverview } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { followLink, navigate, useLocation } from "../lib/router"
import { useQuery } from "../lib/use-query"
import { APPS_EVENTS_PATH, useServerEvents } from "../lib/widget-events"
import { PageShell } from "../shell/page-shell"
import { allRows, appPath, displayPath, LIST_PATH, viewOf, type AppsView } from "./apps-model"
import { Board } from "./apps/board"
import { InstallPage } from "./apps/install"
import type { Draft } from "./apps/now"
import { PhonePages } from "./apps/phone"
import { Rail } from "./apps/rail"
import { StorePage } from "./apps/store"
import { UpdatesPage } from "./apps/updates"
import { Workspace } from "./apps/workspace"
import { INSTALL_PATH, searchPath } from "./store-model"

const SAFETY_MS = 60_000

function toTop(el: HTMLElement | null) {
  el?.closest('[data-slot="phone-layout-body"]')?.scrollTo(0, 0)
}

function AppsPanel({ view, draft, before }: { view: AppsView; draft: Draft; before: string }) {
  const overview = useQuery("apps:overview", () => appsOverview(), SAFETY_MS)
  useServerEvents(APPS_EVENTS_PATH, overview.reload)
  const data = overview.data
  const failed = overview.error !== undefined
  const target =
    view.kind === "display" && (data || failed) ? displayPath(data ?? { apps: [] }, view.display) : undefined
  useEffect(() => {
    if (target) navigate(target, true)
  }, [target])
  const rows = useMemo(() => (data ? allRows(data) : []), [data])
  const place =
    view.kind === "app" ? `${view.app}/${view.tab}` : view.kind === "phone" ? `phone/${view.part}` : view.kind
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
          draft={draft}
        />
      )
      break
    case "updates":
      detail = <UpdatesPage overview={data} reload={overview.reload} />
      break
    case "install":
      detail = <InstallPage overview={data} source={view.source} q={view.q} reload={overview.reload} />
      break
    case "store":
      detail = (
        <StorePage
          key={`${view.source}/${view.id}`}
          source={view.source}
          id={view.id}
          overview={data}
          onBack={() => navigate(before)}
          backLabel={t(before.startsWith(INSTALL_PATH) ? "apps.store.back" : "apps.store.backToApp")}
        />
      )
      break
    case "phone":
      detail = (
        <PhonePages part={view.part} display={view.display} overview={data} error={failed} reload={overview.reload} />
      )
      break
    case "board":
      detail = <Board overview={data} error={failed} reload={overview.reload} />
      break
    default:
      detail = <AppListSkeleton rows={4} className="p-5" />
  }
  return (
    <PageShell
      section="apps"
      status={data ? t("apps.page.status", { apps: data.apps.length, updates: data.updates }) : undefined}
    >
      <div className="size-full min-h-0 min-w-0" onClick={followLink}>
        <PhoneLayout
          {...kitProps.phoneLayout}
          list={<Rail overview={data} error={failed} onRetry={overview.reload} view={view} />}
          detail={
            <>
              <div key={place} ref={toTop} />
              {detail}
            </>
          }
          view={view.kind === "board" && !view.all ? "list" : "detail"}
          onBack={() => navigate(LIST_PATH)}
          detailHeader={false}
          listWidth="19.25rem"
          listLabel={t("apps.list.yours")}
          detailLabel={t("apps.detail.label")}
        />
      </div>
    </PageShell>
  )
}

export default function AppsPage() {
  const location = useLocation()
  const view = viewOf(location)
  const app = view.kind === "app" ? view.app : ""
  const [drafts, setDrafts] = useState<Readonly<Record<string, string>>>({})
  const [before, setBefore] = useState(INSTALL_PATH)
  const back =
    view.kind === "install"
      ? searchPath(view.source, view.q)
      : view.kind === "app"
        ? appPath(view.app, view.tab)
        : view.kind === "store"
          ? before
          : INSTALL_PATH
  if (before !== back) setBefore(back)
  return (
    <AppsPanel
      view={view}
      before={before}
      draft={{ text: drafts[app] ?? "", onChange: (text) => setDrafts((d) => ({ ...d, [app]: text })) }}
    />
  )
}
