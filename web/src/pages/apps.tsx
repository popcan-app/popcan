import { AppListSkeleton, PhoneLayout } from "@popcan/ui"
import { useEffect, useMemo, useState } from "react"
import { appsOverview } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { followLink, navigate, useLocation } from "../lib/router"
import { useQuery } from "../lib/use-query"
import { APPS_EVENTS_PATH, useServerEvents } from "../lib/widget-events"
import type { RouteProps } from "../routes"
import { PageShell } from "../shell/page-shell"
import { allRows, displayPath, LIST_PATH, viewOf, type AppsView } from "./apps-model"
import { Board } from "./apps/board"
import type { Draft } from "./apps/now"
import { PhonePage } from "./apps/phone"
import { Rail } from "./apps/rail"
import { InstallPage, StorePage, UpdatesPage } from "./apps/soon"
import { Workspace } from "./apps/workspace"

const SAFETY_MS = 60_000

function toTop(el: HTMLElement | null) {
  el?.closest('[data-slot="phone-layout-body"]')?.scrollTo(0, 0)
}

function AppsPanel({ view, draft }: { view: AppsView; draft: Draft }) {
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
  const place = view.kind === "app" ? `${view.app}/${view.tab}` : view.kind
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
      detail = <UpdatesPage overview={data} />
      break
    case "install":
      detail = <InstallPage overview={data} />
      break
    case "store":
      detail = <StorePage />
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

export default function AppsPage({ match }: RouteProps) {
  const view = viewOf(useLocation())
  const app = view.kind === "app" ? view.app : ""
  const [drafts, setDrafts] = useState<Readonly<Record<string, string>>>({})
  if (view.kind === "phone") return <PhonePage match={match} />
  return (
    <AppsPanel
      view={view}
      draft={{ text: drafts[app] ?? "", onChange: (text) => setDrafts((d) => ({ ...d, [app]: text })) }}
    />
  )
}
