import type { AppPost, AppPostLink, InboxPost, InboxPosts } from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { clock, dayOf, shortDate } from "../../lib/format"
import { isWeb } from "../../lib/open-app"

const DAY = 86_400

/** The one post a row of the Inbox stands for; nothing when it gathers several. */
export function onlyPost(p: InboxPosts): string | undefined {
  if (p.post) return p.post
  return p.last.length === 1 && p.leftOut === 0 ? p.last[0]?.id : undefined
}

/** A line of a row. With an address it is a mail to somebody who is not in Popcan, and has no words. */
export type Line = InboxPost & { to?: string }

/** What stands for a message in one line: its words, or its title when it has none. */
export const lineOf = (p: Line): string =>
  p.to ? t("appposts.for.mailTo", { address: p.to }) : p.text || p.title || t("mailp.noSubject")

/** The title and the line under it of a row that stands for one message. */
export function singleOf(p: Line): { title: string; text: string } {
  if (p.to) return { title: lineOf(p), text: t("appposts.for.notSent") }
  return p.title ? { title: p.title, text: p.text } : { title: lineOf(p), text: "" }
}

/** How many of a day are kept but not among those shown. */
export const restOf = (p: InboxPosts): number => Math.max(0, p.count - p.leftOut - p.last.length)

/** A moment for the middle of a sentence: "today at 18:42". */
export function atText(at: number, now: number): string {
  const day = dayOf(at, now)
  return t(`appposts.at.${day}`, { time: clock(at), date: shortDate(at) })
}

export const daysKept = (p: Pick<AppPost, "at" | "until">): number => Math.max(1, Math.round((p.until - p.at) / DAY))

/** Only the app's own pages are opened, and only over the web. */
export const opens = (link: AppPostLink | undefined): link is AppPostLink & { own: true } =>
  link !== undefined && link.own && isWeb(link.url)

/** An address as people read it, without what may be secret in it. */
export function shortAddress(url: string): string {
  if (!URL.canParse(url)) return url
  const { host, pathname } = new URL(url)
  return pathname === "/" ? host : host + pathname
}

export function headText(p: AppPost, now: number): string {
  const key: MessageKey =
    p.kind === "message"
      ? "appposts.post.message"
      : p.for.who === "you"
        ? "appposts.post.mailYou"
        : "appposts.post.mail"
  return t(key, { when: atText(p.at, now) })
}
