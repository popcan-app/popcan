import type { NewsBlock, NewsItem, NewsTag } from "@popcan/ui"
import type { LinkNewsItem } from "../api/api.gen"
import type { MessageKey } from "../i18n"
import { assetSrc } from "./link-model"

export const NEWS_FILTERS = ["all", "unread", "release", "image", "tip", "product"] as const
export type NewsFilter = (typeof NEWS_FILTERS)[number]

export const NEWS_FILTER_LABELS: Record<NewsFilter, MessageKey> = {
  all: "newsp.filter.all",
  unread: "newsp.filter.unread",
  release: "news.filter.releases",
  image: "news.filter.images",
  tip: "news.filter.tips",
  product: "news.filter.product",
}

export type NewsTagKind = NonNullable<LinkNewsItem["tag"]>

export function isNewsFilter(v: string): v is NewsFilter {
  return (NEWS_FILTERS as readonly string[]).includes(v)
}

const TONES: Record<LinkNewsItem["severity"], NewsTag["tone"]> = {
  info: "primary",
  warning: "warn",
  critical: "danger",
}

const TAG_TONES: Record<NewsTagKind, NewsTag["tone"]> = {
  release: "primary",
  image: "ok",
  tip: "agent",
  product: "neutral",
}

export interface NewsLabels {
  severity: (s: LinkNewsItem["severity"]) => string
  tag: (t: NewsTagKind) => string
}

function newsTag(it: LinkNewsItem, labels: NewsLabels): NewsTag {
  if (it.severity === "info" && it.tag && Object.hasOwn(TAG_TONES, it.tag))
    return { label: labels.tag(it.tag), tone: TAG_TONES[it.tag] }
  return { label: labels.severity(it.severity), tone: TONES[it.severity] ?? "neutral" }
}

const FRESH_SECONDS = 7 * 86_400
const MAX_BLOCKS = 200
const MAX_BODY = 20_000

export interface NewsView extends NewsItem {
  image?: string
  body: string
  pinned: boolean
}

export function newsView(it: LinkNewsItem, nowMs: number, locale: string, labels: NewsLabels): NewsView {
  const d = new Date(it.publishAt * 1000)
  const valid = Number.isFinite(d.getTime())
  return {
    id: it.id,
    title: it.title,
    date: valid ? new Intl.DateTimeFormat(locale, { month: "short", day: "numeric" }).format(d) : "",
    dateTime: valid ? d.toISOString().slice(0, 10) : undefined,
    tag: newsTag(it, labels),
    summary: firstParagraph(it.body),
    unread: !it.read,
    isNew: !it.read && nowMs / 1000 - it.publishAt < FRESH_SECONDS,
    image: assetSrc(it.image),
    body: it.body,
    pinned: it.pinned,
  }
}

export function firstParagraph(body: string): string {
  for (const b of newsBlocks(body)) if (b.type === "paragraph") return b.text
  return ""
}

const BULLET = /^\s*[-*•]\s+/
const NUMBERED = /^\s*\d{1,3}[.)]\s+/
const HEADING = /^#{1,6}\s+/

export function newsBlocks(body: string): NewsBlock[] {
  const out: NewsBlock[] = []
  const chunks = body
    .slice(0, MAX_BODY)
    .replace(/\r\n?/g, "\n")
    .split(/\n{2,}/)
  for (const chunk of chunks) {
    if (out.length >= MAX_BLOCKS) break
    const lines = chunk.split("\n").filter((l) => l.trim() !== "")
    if (lines.length === 0) continue
    const first = lines[0] ?? ""
    if (lines.length === 1 && HEADING.test(first)) {
      out.push({ type: "heading", text: first.replace(HEADING, "").trim() })
    } else if (lines.every((l) => BULLET.test(l))) {
      out.push({ type: "list", items: lines.map((l) => l.replace(BULLET, "").trim()) })
    } else if (lines.every((l) => NUMBERED.test(l))) {
      out.push({ type: "list", ordered: true, items: lines.map((l) => l.replace(NUMBERED, "").trim()) })
    } else {
      out.push({ type: "paragraph", text: lines.join("\n").trim() })
    }
  }
  return out
}

export function pickSelected(items: readonly { id: string }[], selected: string | undefined): string | undefined {
  if (selected && items.some((i) => i.id === selected)) return selected
  return items[0]?.id
}
