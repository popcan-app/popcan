import { cn, Progress, type ButtonProps } from "@popcan/ui"
import { useState } from "react"
import type { ServerApp } from "../../api/api.gen"
import { t } from "../../i18n"
import { followLink, navigate } from "../../lib/router"
import { afterNotice } from "../packs/notice"
import { Act } from "../settings/quiet"
import { tried } from "./bits"
import { installNow, updateNow } from "./install"
import { stateText } from "./model"
import { offerPath, openAt, serverAppPath } from "./paths"
import { percentOf, standingOf } from "./shop-model"

type Look = Pick<ButtonProps, "size" | "variant" | "className">

function Goes({ to, label, name, ...look }: { to: string; label: string; name: string } & Look) {
  return (
    <Act asChild {...look}>
      <a href={to} onClick={followLink} aria-label={name}>
        {label}
      </a>
    </Act>
  )
}

export function Updates({ app, onChanged, ...look }: { app: ServerApp; onChanged: () => void } & Look) {
  const [busy, setBusy] = useState(false)
  const update = () => {
    setBusy(true)
    void tried(async () => {
      if (await updateNow(app.id)) onChanged()
      else navigate(serverAppPath(app.id, "versions"))
    }).then(() => setBusy(false))
  }
  return (
    <Act
      {...look}
      loading={busy}
      aria-label={t("serverapps.shop.update", { title: app.title || app.id })}
      onClick={update}
    >
      {t("serverapps.version.do")}
    </Act>
  )
}

/** How far the work on an app is, as small as a button. */
export function Going({ app, className }: { app: ServerApp; className?: string }) {
  const { job } = app
  if (!job) return null
  const percent = percentOf(job)
  const label =
    job.kind === "install" ? t("serverapps.shop.installing", { title: app.title || app.id }) : stateText(app)
  return (
    <span className={cn("grid w-20 shrink-0 gap-1.5 text-end text-xs text-muted-foreground tabular-nums", className)}>
      {percent === null ? stateText(app) : t("serverapps.shop.percent", { percent })}
      <Progress value={percent} label={label} />
    </span>
  )
}

/** The one button of an app in the shop: install, look, open or update. */
export function Take({
  offer,
  app,
  agent = false,
  onChanged,
  ...look
}: {
  offer: { app: string; title: string; checked: boolean }
  /** The same app when it is on the server already */
  app: ServerApp | undefined
  /** An agent is connected, so the page of the app comes first with both ways */
  agent?: boolean
  onChanged: () => void
} & Look) {
  const [busy, setBusy] = useState(false)
  const { title } = offer
  switch (standingOf(app)) {
    case "works":
      return app && <Going app={app} />
    case "open":
      return (
        <Goes
          {...look}
          to={openAt(app ?? { id: offer.app, pages: [] })}
          label={t("serverapps.action.open")}
          name={t("serverapps.shop.open", { title })}
        />
      )
    case "update":
      return app && <Updates {...look} app={app} onChanged={onChanged} />
    case "look":
      return (
        <Goes
          {...look}
          to={serverAppPath(offer.app)}
          label={t("serverapps.shop.look")}
          name={t("serverapps.shop.lookAt", { title })}
        />
      )
    default:
  }
  if (!offer.checked)
    return (
      <Goes
        {...look}
        to={offerPath(offer.app, false)}
        label={t("serverapps.shop.look")}
        name={t("serverapps.shop.lookAt", { title })}
      />
    )
  if (agent)
    return (
      <Goes
        {...look}
        to={offerPath(offer.app)}
        label={t("serverapps.setup.short")}
        name={t("serverapps.setup.shortOf", { title })}
      />
    )
  const install = () => {
    setBusy(true)
    void tried(async () => {
      let done = false
      const yes = await afterNotice(async () => {
        done = await installNow(offer.app)
      })
      if (done) onChanged()
      else if (yes) navigate(offerPath(offer.app))
    }).then(() => setBusy(false))
  }
  return (
    <Act {...look} loading={busy} aria-label={t("serverapps.shop.install", { title })} onClick={install}>
      {t("serverapps.review.install")}
    </Act>
  )
}
