import { Button } from "@popcan/ui"
import type { ReactNode } from "react"
import { dateTime } from "../lib/format"
import { t } from "../i18n"
import { panelPath, type CardProps } from "./card-props"
import { webLink } from "./sign-in-model"

interface CardLinkProps extends Pick<CardProps, "open" | "panel"> {
  link: string
  children: ReactNode
}

/** The way to a page of the panel: a button where the host opens links, a plain link elsewhere. */
export function CardLink({ link, open, panel, children }: CardLinkProps) {
  const url = panel ? panelPath(link) : webLink(link)
  if (!url) return null
  return open ? (
    <div>
      <Button onClick={() => open(url)}>{children}</Button>
    </div>
  ) : (
    <a
      href={url}
      target="_blank"
      rel="noopener noreferrer"
      className="min-w-0 text-sm underline [overflow-wrap:anywhere]"
    >
      {children}
    </a>
  )
}

export function AsOf({ at }: { at: number }) {
  return at > 0 ? (
    <p className="text-xs text-muted-foreground tabular-nums">{t("cards.asOf", { time: dateTime(at) })}</p>
  ) : null
}
