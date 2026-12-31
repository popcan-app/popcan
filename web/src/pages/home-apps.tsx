import { AppIcon, StatusDot } from "@popcan/ui"
import { serverAppsList, serverShelfList, type ServerApp } from "../api/api.gen"
import { t } from "../i18n"
import { followLink } from "../lib/router"
import { useQuery } from "../lib/use-query"
import { useServerEvents } from "../lib/widget-events"
import { homeApps } from "./home-model"
import { JOBS_EVENTS_PATH } from "./server-apps/bits"
import { canOpen, stateDot, stateText } from "./server-apps/model"
import { MINE_PATH, offerPath, openAt, SERVER_PATH, serverAppPath } from "./server-apps/paths"
import { Act } from "./settings/quiet"

const SLOW = 60_000

interface Shown {
  id: string
  title: string
  iconPath?: string
  to: string
  app?: ServerApp
}

function Mark({ app }: { app: ServerApp }) {
  if (canOpen(app)) return app.newer ? <StatusDot status="busy" label={t("serverapps.version.new")} /> : null
  return <StatusDot status={stateDot(app)} label={stateText(app)} />
}

const Tile = ({ title, iconPath, to, app }: Shown) => (
  <li className="min-w-0">
    <a
      href={to}
      onClick={followLink}
      className="grid h-full min-w-0 content-start justify-items-center gap-2.5 rounded-2xl px-1 py-3 text-center outline-hidden hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring"
    >
      <AppIcon name={title} src={iconPath} size="xl" />
      <span className="flex max-w-full items-center gap-1.5 text-sm font-medium">
        {app && <Mark app={app} />}
        <span dir="auto" className="truncate">
          {title}
        </span>
      </span>
    </a>
  </li>
)

/** What a new server could begin with. */
function useStart(wanted: boolean): Shown[] {
  const q = useQuery(`home-shop:${wanted}`, () => (wanted ? serverShelfList() : Promise.resolve(undefined)))
  const { apps = [], start = [] } = q.data ?? {}
  return start.flatMap((id) => {
    const offer = apps.find((a) => a.app === id)
    return offer ? [{ id, title: offer.title, iconPath: offer.iconPath, to: offerPath(id) }] : []
  })
}

/** The apps on the server, one press away; without any, a few to begin with. */
export function YourApps() {
  const q = useQuery("server-apps", () => serverAppsList(), SLOW)
  useServerEvents(JOBS_EVENTS_PATH, q.reload)
  const mine = homeApps(q.data ?? [])
  const empty = q.data !== undefined && mine.length === 0
  const start = useStart(empty)
  const shown: Shown[] = empty
    ? start
    : mine.map((app) => ({
        id: app.id,
        title: app.title || app.id,
        iconPath: app.iconPath,
        to: canOpen(app) ? openAt(app) : serverAppPath(app.id),
        app,
      }))
  if (!q.data) return null
  return (
    <section
      aria-labelledby="home-apps"
      className="squircle grid min-w-0 gap-1 rounded-3xl bg-surface-2 px-4 pt-3 pb-4 max-md:px-2.5"
    >
      <div className="flex min-h-9 items-center justify-between gap-2 ps-1.5">
        <h2 id="home-apps" className="text-title font-medium tracking-tight">
          {t("serverapps.list.apps")}
        </h2>
        <Act asChild variant="quiet">
          <a href={empty ? SERVER_PATH : MINE_PATH} onClick={followLink}>
            {t(empty ? "serverapps.mine.toShop" : "serverapps.mine.all")}
          </a>
        </Act>
      </div>
      {shown.length > 0 && (
        <ul aria-labelledby="home-apps" className="grid grid-cols-6 gap-1 max-md:grid-cols-3">
          {shown.map((one) => (
            <Tile key={one.id} {...one} />
          ))}
        </ul>
      )}
      {empty && (
        <p className="px-1.5 text-sm text-pretty text-muted-foreground">
          {t(shown.length > 0 ? "serverapps.mine.start" : "serverapps.mine.none")}
        </p>
      )}
    </section>
  )
}
