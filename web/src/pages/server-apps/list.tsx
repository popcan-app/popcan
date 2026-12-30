import { useState } from "react"
import { serverAppsBring, type ServerApp, type ServerAppAway } from "../../api/api.gen"
import { t } from "../../i18n"
import { bytes } from "../../lib/format"
import { followLink, navigate } from "../../lib/router"
import { Act, Ask } from "../settings/quiet"
import { AwayRow, useAways } from "./away"
import { Icon, Notice, StateLine, tried } from "./bits"
import { byState, canOpen, lacksData, works } from "./model"
import { OpenApp } from "./open"
import { serverAppPath, shopPath } from "./paths"
import { Going, Updates } from "./take"
import { Top } from "./top"

function AppRow({ app, reload }: { app: ServerApp; reload: () => void }) {
  const title = app.title || app.id
  return (
    <li className="relative flex min-h-20 min-w-0 items-center gap-4 py-3">
      <Icon app={{ ...app, title }} className="size-13" />
      <div className="grid min-w-0 flex-1 gap-0.5">
        <h3 className="min-w-0">
          <a
            href={serverAppPath(app.id)}
            onClick={followLink}
            dir="auto"
            className="block truncate text-md font-medium outline-hidden after:absolute after:inset-0 focus-visible:after:outline-2 focus-visible:after:outline-ring"
          >
            {title}
          </a>
        </h3>
        <span className="text-sm text-muted-foreground">
          <StateLine app={app}>
            {app.state === "removed" && !works(app.job) && (
              <span>
                {app.disk > 0
                  ? t("serverapps.away.keptHereSize", { size: bytes(app.disk) })
                  : t("serverapps.away.keptHere")}
              </span>
            )}
            {app.server && <span>{t("serverapps.place.on", { name: app.server })}</span>}
            {app.newer && app.state !== "removed" && <span>{t("serverapps.version.new")}</span>}
            {app.asks && app.state !== "draft" && <span>{t("serverapps.asks.change")}</span>}
          </StateLine>
        </span>
      </div>
      <span className="relative flex shrink-0 gap-2">
        {works(app.job) ? (
          <Going app={app} />
        ) : (
          <>
            {app.newer && canOpen(app) && <Updates app={app} onChanged={reload} />}
            <OpenApp app={app} label={t("serverapps.shop.open", { title })} />
          </>
        )}
      </span>
    </li>
  )
}

function Part({
  title,
  hint,
  apps,
  aways = NONE,
  reload,
}: {
  title: string
  hint?: string
  apps: readonly ServerApp[]
  /** Those of which only a copy is left */
  aways?: readonly ServerAppAway[]
  reload: () => void
}) {
  if (apps.length + aways.length === 0) return null
  return (
    <section aria-label={title} className="grid min-w-0 gap-2">
      <h2 className="text-title font-medium">{title}</h2>
      {hint && <p className="text-sm text-muted-foreground">{hint}</p>}
      <ul className="grid min-w-0 divide-y divide-border border-y border-border">
        {apps.map((a) => (
          <AppRow key={a.id} app={a} reload={reload} />
        ))}
        {aways.map((a) => (
          <AwayRow key={a.id} app={a} />
        ))}
      </ul>
    </section>
  )
}

/** After a restore on a new server: all apps at once, whether the owner has other servers or not. */
function BringAll({ apps, reload }: { apps: readonly ServerApp[]; reload: () => void }) {
  const [asking, setAsking] = useState(false)
  const [busy, setBusy] = useState(false)
  const [none, setNone] = useState(false)
  const bare = apps.filter((a) => lacksData(a) && a.state !== "removed" && !works(a.job))
  if (bare.length === 0) return null
  const bring = () => {
    setBusy(true)
    void tried(() =>
      serverAppsBring()
        .then((now) => setNone(!now.some((a) => works(a.job))))
        .finally(reload),
    ).then(() => setBusy(false))
  }
  return (
    <Notice
      title={t("serverapps.list.bring.title", { count: bare.length })}
      end={
        <>
          <Act variant="neutral" loading={busy} onClick={() => setAsking(true)}>
            {t("serverapps.list.bring.do")}
          </Act>
          {none && <Act onClick={() => navigate("/backups")}>{t("serverapps.copies.toBackups")}</Act>}
        </>
      }
    >
      <p>{t(none ? "serverapps.list.bring.none" : "serverapps.list.bring.text")}</p>
      <Ask
        open={asking}
        onClose={() => setAsking(false)}
        title={t("serverapps.list.bring.ask")}
        description={t("serverapps.list.bring.askText")}
        confirm={t("serverapps.list.bring.confirm")}
        onConfirm={bring}
      />
    </Notice>
  )
}

const NONE: readonly ServerAppAway[] = []

const isNamed = (name: string, query: string) => name.toLowerCase().includes(query.trim().toLowerCase())

/** The apps that are on the server, those that wait for a yes and the data of removed ones. */
export function ServerAppsList({ apps, reload }: { apps: readonly ServerApp[]; reload: () => void }) {
  const [query, setQuery] = useState("")
  const { waiting, here, removed } = byState(apps.filter((a) => isNamed(a.title || a.id, query)))
  const all = useAways(apps.some((a) => works(a.job))).data ?? []
  const aways = all.filter((a) => a.way !== "back" && isNamed(a.title || a.app, query))
  const count = byState(apps).here.length
  const none = waiting.length + here.length + removed.length + aways.length === 0
  const nothing = apps.length + all.length === 0
  return (
    <>
      <Top view="mine" count={count} query={query} onQuery={setQuery} />
      {none && (
        <div className="grid justify-items-start gap-4">
          <div role="status" className="grid gap-2">
            <h2 className="text-2xl font-medium tracking-tight [overflow-wrap:anywhere]">
              {nothing ? t("serverapps.mine.none") : t("serverapps.mine.notFound", { query: query.trim() })}
            </h2>
            {nothing && <p className="text-base text-pretty text-muted-foreground">{t("serverapps.mine.noneText")}</p>}
          </div>
          <Act size="lg" variant="neutral" onClick={() => navigate(shopPath(query, "all"))}>
            {t("serverapps.mine.toShop")}
          </Act>
        </div>
      )}
      <BringAll apps={apps} reload={reload} />
      <Part title={t("serverapps.list.waiting")} apps={waiting} reload={reload} />
      <Part title={t("serverapps.list.apps")} apps={here} reload={reload} />
      <Part
        title={t("serverapps.list.away")}
        hint={t("serverapps.list.awayHint")}
        apps={removed}
        aways={aways}
        reload={reload}
      />
    </>
  )
}
