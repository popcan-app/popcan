import { useState } from "react"
import { serverAppsBring, type ServerApp } from "../../api/api.gen"
import { t } from "../../i18n"
import { followLink, navigate } from "../../lib/router"
import { Act, Ask } from "../settings/quiet"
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
  reload,
}: {
  title: string
  hint?: string
  apps: readonly ServerApp[]
  reload: () => void
}) {
  if (apps.length === 0) return null
  return (
    <section aria-label={title} className="grid min-w-0 gap-2">
      <h2 className="text-title font-medium">{title}</h2>
      {hint && <p className="text-sm text-muted-foreground">{hint}</p>}
      <ul className="grid min-w-0 divide-y divide-border border-y border-border">
        {apps.map((a) => (
          <AppRow key={a.id} app={a} reload={reload} />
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

const isNamed = (app: ServerApp, query: string) =>
  (app.title || app.id).toLowerCase().includes(query.trim().toLowerCase())

/** The apps that are on the server, those that wait for a yes and the data of removed ones. */
export function ServerAppsList({ apps, reload }: { apps: readonly ServerApp[]; reload: () => void }) {
  const [query, setQuery] = useState("")
  const { waiting, here, removed } = byState(apps.filter((a) => isNamed(a, query)))
  const count = apps.filter((a) => a.state !== "removed").length
  const none = waiting.length + here.length + removed.length === 0
  return (
    <>
      <Top view="mine" count={count} query={query} onQuery={setQuery} />
      {none && (
        <div className="grid justify-items-start gap-4">
          <div role="status" className="grid gap-2">
            <h2 className="text-2xl font-medium tracking-tight [overflow-wrap:anywhere]">
              {apps.length === 0 ? t("serverapps.mine.none") : t("serverapps.mine.notFound", { query: query.trim() })}
            </h2>
            {apps.length === 0 && (
              <p className="text-base text-pretty text-muted-foreground">{t("serverapps.mine.noneText")}</p>
            )}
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
        title={t("serverapps.list.removed")}
        hint={t("serverapps.list.removedHint")}
        apps={removed}
        reload={reload}
      />
    </>
  )
}
