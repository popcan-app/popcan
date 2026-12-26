import { AppIcon, Empty } from "@popcan/ui"
import type { ServerApp } from "../../api/api.gen"
import { t } from "../../i18n"
import { followLink, navigate } from "../../lib/router"
import { Act } from "../settings/quiet"
import { Lead, StateLine } from "./bits"
import { byState, canOpen } from "./model"
import { ADD_PATH, serverAppPath } from "./paths"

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
      {canOpen(app) && (
        <Act asChild>
          <a
            href={app.address}
            target="_blank"
            rel="noreferrer"
            aria-label={`${t("serverapps.action.open")}: ${app.title || app.id}`}
          >
            {t("serverapps.action.open")}
          </a>
        </Act>
      )}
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

export function ServerAppsList({ apps }: { apps: readonly ServerApp[] }) {
  const { waiting, here, removed } = byState(apps)
  const add = (
    <Act variant="neutral" onClick={() => navigate(ADD_PATH)}>
      {t("serverapps.list.add")}
    </Act>
  )
  if (apps.length === 0)
    return <Empty title={t("serverapps.list.empty.title")} description={t("serverapps.list.empty.text")} action={add} />
  return (
    <>
      <Lead title={t("serverapps.list.title")} end={add}>
        {t("serverapps.list.about")}
      </Lead>
      <Part title={t("serverapps.list.waiting")} apps={waiting} />
      <Part title={t("serverapps.list.apps")} apps={here} />
      <Part title={t("serverapps.list.removed")} hint={t("serverapps.list.removedHint")} apps={removed} />
    </>
  )
}
