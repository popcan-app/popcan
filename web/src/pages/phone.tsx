import { AppListSkeleton } from "@popcan/ui"
import { useEffect } from "react"
import { appsOverview } from "../api/api.gen"
import { t } from "../i18n"
import { followLink, navigate, useLocation } from "../lib/router"
import { useQuery } from "../lib/use-query"
import { APPS_EVENTS_PATH, useServerEvents } from "../lib/widget-events"
import { PageShell } from "../shell/page-shell"
import { phoneLine } from "./apps-model"
import { PhonePages } from "./phone/index"
import { displayPath, phoneViewOf } from "./phone-view"

const SAFETY_MS = 60_000

function toTop(el: HTMLElement | null) {
  el?.parentElement?.scrollTo(0, 0)
}

export default function PhonePage() {
  const view = phoneViewOf(useLocation())
  const overview = useQuery("apps:overview", () => appsOverview(), SAFETY_MS)
  useServerEvents(APPS_EVENTS_PATH, overview.reload)
  const data = overview.data
  const failed = overview.error !== undefined
  const target =
    view.kind === "display" && (data || failed) ? displayPath(data ?? { apps: [] }, view.display) : undefined
  useEffect(() => {
    if (target) navigate(target, true)
  }, [target])
  return (
    <PageShell section="phone" status={data ? phoneLine(data.phone) : undefined}>
      <div
        aria-label={t("apps.phone.title")}
        role="region"
        className="@container/phone-layout size-full min-h-0 min-w-0 overflow-auto bg-surface [scrollbar-width:thin]"
        onClick={followLink}
      >
        <div key={view.kind === "part" ? view.part : view.kind} ref={toTop} />
        {view.kind === "part" ? (
          <PhonePages part={view.part} display={view.display} overview={data} error={failed} reload={overview.reload} />
        ) : (
          <AppListSkeleton rows={4} className="p-5" />
        )}
      </div>
    </PageShell>
  )
}
