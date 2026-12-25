import { useEffect, useRef } from "react"
import { appsOverview } from "../api/api.gen"
import { t } from "../i18n"
import { followLink, useLocation } from "../lib/router"
import { useNarrow } from "../lib/use-narrow"
import { useQuery } from "../lib/use-query"
import { APPS_EVENTS_PATH, useServerEvents } from "../lib/widget-events"
import { ItemPlaceProvider, useItemPlace } from "../shell/item-head"
import { PageShell } from "../shell/page-shell"
import { useShellStatus } from "../shell/status"
import { phoneLine } from "./apps-model"
import { awayTitle } from "./machines/model"
import { PhonePages } from "./phone/index"
import { phoneViewOf, type PhonePart } from "./phone-view"

const SAFETY_MS = 60_000

/** Puts the reader at the start of a part when the owner goes from one part of the phone to another. */
function usePartStart(part: PhonePart) {
  const region = useRef<HTMLDivElement>(null)
  const shown = useRef(part)
  useEffect(() => {
    const el = region.current
    if (!el || shown.current === part) return
    shown.current = part
    el.scrollTo(0, 0)
    const start = el.querySelector<HTMLElement>("h1") ?? el
    start.tabIndex = -1
    start.focus({ preventScroll: true })
  }, [part])
  return region
}

export default function PhonePage() {
  const view = phoneViewOf(useLocation())
  const overview = useQuery("apps:overview", () => appsOverview(), SAFETY_MS)
  useServerEvents(APPS_EVENTS_PATH, overview.reload)
  const data = overview.data
  const away = useShellStatus().data?.phoneAway
  const narrow = useNarrow()
  const region = usePartStart(view.part)
  const { inside, leading, place } = useItemPlace()
  return (
    <PageShell
      section="phone"
      status={!narrow && data ? (away ? awayTitle({ code: away }) : phoneLine(data.phone)) : undefined}
      leading={leading}
      inside={inside}
    >
      <div
        ref={region}
        aria-label={t("apps.phone.title")}
        role="region"
        className="@container/phone-layout size-full min-h-0 min-w-0 overflow-auto bg-surface outline-hidden [scrollbar-width:thin]"
        onClick={followLink}
      >
        <ItemPlaceProvider value={place}>
          <PhonePages
            part={view.part}
            display={view.display}
            overview={data}
            error={overview.error !== undefined}
            reload={overview.reload}
          />
        </ItemPlaceProvider>
      </div>
    </PageShell>
  )
}
