import { AppIcon } from "@popcan/ui"
import { useState } from "react"
import { serverAppsBring, type ServerApp } from "../../api/api.gen"
import { t } from "../../i18n"
import { followLink, navigate } from "../../lib/router"
import { Act, Ask } from "../settings/quiet"
import { Lead, Notice, StateLine, tried } from "./bits"
import { byState, lacksData, works } from "./model"
import { OpenApp } from "./open"
import { ADD_PATH, serverAppPath } from "./paths"
import { Shelf } from "./shelf"

function AppRow({ app }: { app: ServerApp }) {
  return (
    <li className="flex min-h-16 min-w-0 items-center gap-3 py-2.5">
      <a
        href={serverAppPath(app.id)}
        onClick={followLink}
        className="flex min-w-0 flex-1 items-center gap-3 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
      >
        <AppIcon name={app.title || app.id} />
        <span className="grid min-w-0 gap-px">
          <span dir="auto" className="text-sm font-medium [overflow-wrap:anywhere]">
            {app.title || app.id}
          </span>
          <span className="text-xs text-muted-foreground">
            <StateLine app={app}>
              {app.server && <span>{t("serverapps.place.on", { name: app.server })}</span>}
              {app.newer && app.state !== "removed" && <span>{t("serverapps.version.new")}</span>}
              {app.asks && app.state !== "draft" && <span>{t("serverapps.asks.change")}</span>}
            </StateLine>
          </span>
        </span>
      </a>
      <OpenApp app={app} label={`${t("serverapps.action.open")}: ${app.title || app.id}`} />
    </li>
  )
}

function Part({ title, hint, apps }: { title: string; hint?: string; apps: readonly ServerApp[] }) {
  if (apps.length === 0) return null
  return (
    <section aria-label={title} className="grid min-w-0 gap-2">
      <h2 className="text-title font-medium">{title}</h2>
      {hint && <p className="text-sm text-muted-foreground">{hint}</p>}
      <ul className="grid min-w-0 divide-y divide-border border-y border-border">
        {apps.map((a) => (
          <AppRow key={a.id} app={a} />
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

export function ServerAppsList({ apps, reload }: { apps: readonly ServerApp[]; reload: () => void }) {
  const { waiting, here, removed } = byState(apps)
  if (apps.length === 0) return <Shelf />
  return (
    <>
      <Lead
        title={t("serverapps.list.title")}
        end={
          <Act variant="neutral" onClick={() => navigate(ADD_PATH)}>
            {t("serverapps.list.add")}
          </Act>
        }
      >
        {t("serverapps.list.about")}
      </Lead>
      <BringAll apps={apps} reload={reload} />
      <Part title={t("serverapps.list.waiting")} apps={waiting} />
      <Part title={t("serverapps.list.apps")} apps={here} />
      <Part title={t("serverapps.list.removed")} hint={t("serverapps.list.removedHint")} apps={removed} />
    </>
  )
}
