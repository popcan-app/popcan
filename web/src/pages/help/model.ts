import type {
  TicketAbout,
  TicketArticle,
  TicketDraft,
  TicketEntry,
  TicketFinding,
  TicketHelp,
  TicketTalk,
  TicketTopic,
} from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { HELP_PATH } from "../../shell/help"

export type Topic = TicketTopic["id"]
export type Why = NonNullable<TicketTalk["why"]>

export const TOPIC_WORDS: Readonly<Record<Topic, MessageKey>> = {
  phone: "help.topic.phone",
  "sign-in": "help.topic.signIn",
  address: "help.topic.address",
  agents: "help.topic.agents",
  calls: "help.topic.calls",
  apps: "help.topic.apps",
  payment: "help.topic.payment",
  security: "help.topic.security",
  other: "help.topic.other",
}

const STATE_WORDS: Readonly<Record<Exclude<TicketTalk["state"], "other">, MessageKey>> = {
  sending: "help.state.sending",
  refused: "help.state.refused",
  unknown: "help.state.unknown",
  "waits-us": "help.state.waitsUs",
  "waits-you": "help.state.waitsYou",
  closed: "help.state.closed",
  deleted: "help.state.deleted",
}

const STATUS_WORDS: Readonly<Record<NonNullable<TicketEntry["status"]>, MessageKey>> = {
  "on-its-way": "help.entry.onItsWay",
  arrived: "help.entry.arrived",
  refused: "help.entry.refused",
  stopped: "help.entry.stopped",
  unknown: "help.entry.unknown",
}

const REFUSED_WORDS: Readonly<Record<NonNullable<TicketEntry["why"]>, MessageKey>> = {
  active: "help.refused.active",
  day: "help.refused.day",
  unanswered: "help.refused.unanswered",
  mode: "help.refused.mode",
  blocked: "help.refused.blocked",
  closed: "help.refused.closed",
  deleted: "help.refused.deleted",
  date: "help.refused.date",
  kind: "help.refused.unknown",
  edge: "help.refused.unknown",
  unknown: "help.refused.unknown",
}

const WHY_WORDS: Readonly<Record<Exclude<Why, "active" | "day">, MessageKey>> = {
  mode: "help.why.mode",
  unanswered: "help.why.unanswered",
  closed: "help.why.closed",
  deleted: "help.why.deleted",
  off: "help.why.off",
  "no-id": "help.why.noId",
  merged: "help.why.merged",
  deleting: "help.why.deleting",
  removed: "help.why.removed",
  "no-key": "help.why.noKey",
  update: "help.why.update",
}

function word(words: Readonly<Record<string, MessageKey>>, id: string | undefined): string | undefined {
  const key = id !== undefined && Object.hasOwn(words, id) ? words[id] : undefined
  return key && t(key)
}

/** A state this panel does not know is not shown at all. */
export const stateWord = (state: TicketTalk["state"]) => word(STATE_WORDS, state)

export function entryWords({ status, why }: Pick<TicketEntry, "status" | "why">): string | undefined {
  const said = word(STATUS_WORDS, status)
  if (status !== "refused") return said
  return `${said}. ${word(REFUSED_WORDS, why) ?? t("help.refused.unknown")}`
}

/** Why nothing can be written; undefined for a code that is no such reason. */
export function whyText(why: string | undefined, help: Pick<TicketHelp, "limits" | "line">): string | undefined {
  if (why === "active") return t("help.why.active", { count: help.limits.active })
  if (why === "day") return t("help.why.day", { count: help.limits.perDay })
  if (why === "mode" && help.line) return help.line
  return word(WHY_WORDS, why)
}

/** How a talk ended or ends, in a sentence. */
export function endText(talk: Pick<TicketTalk, "state" | "closedBy" | "closing">): string | undefined {
  if (talk.closing) return t("help.end.closing")
  if (talk.state === "deleted") return t(talk.closedBy === "you" ? "help.end.deleted.you" : "help.end.deleted.other")
  if (talk.state !== "closed") return undefined
  return t(`help.end.closed.${talk.closedBy ?? "unknown"}`)
}

export const isEnded = ({ state }: Pick<TicketTalk, "state">) => state === "closed" || state === "deleted"

/** Topics where nothing stands before the letter. */
export const isDirect = (topic: Topic): boolean => topic === "payment" || topic === "security"

/** Topics that lead somewhere: with an article, or where a letter is possible or will be again by itself. */
export const topicsToShow = (help: Pick<TicketHelp, "topics" | "articles">): TicketTopic[] =>
  help.topics.filter(
    (o) => o.mayWrite || o.why === "active" || o.why === "day" || help.articles.some((a) => a.topic === o.id),
  )

export const talkPath = (ticket: string) => `${HELP_PATH}?ticket=${encodeURIComponent(ticket)}`
export const topicPath = (topic: Topic) => `${HELP_PATH}?topic=${topic}`
export const writePath = (topic: Topic) => `${HELP_PATH}?topic=${topic}&write=1`

export const topicOf = (value: string | null): Topic | undefined =>
  value !== null && Object.hasOwn(TOPIC_WORDS, value) ? (value as Topic) : undefined

/** Where the news on Home leads: into the one talk that has some, else to the list. */
export function newsPath({ talks }: Pick<TicketHelp, "talks">): string {
  const [first, second] = talks.filter((o) => o.unread > 0)
  return first && !second ? talkPath(first.ticket) : HELP_PATH
}

const size = (text: string) => new TextEncoder().encode(JSON.stringify(text)).length - 2

/** By how many characters a text is too long, counted from its end. */
export function tooLongBy(text: string, limit: number): number {
  if (size(text) <= limit) return 0
  let fits = 0
  let over = text.length
  while (over - fits > 1) {
    const middle = (fits + over) >> 1
    if (size(text.slice(0, middle)) <= limit) fits = middle
    else over = middle
  }
  return text.length - fits
}

export const MAX_ARTICLES = 10
const MAX_CHECKS = 20

/** What the owner did on the way to a letter. It stays on this server until it is sent. */
export interface Tried {
  topic?: Topic
  text: string
  opened: readonly string[]
  didNotHelp: readonly string[]
  /** What the owner said about a part of what goes along */
  chosen: Readonly<Record<string, boolean>>
  /** The parts a kept draft had: another one was left out */
  kept?: readonly string[]
}

export interface Part {
  id: string
  on: boolean
  what: { version: string } | { article: string } | { check: TicketFinding }
}

export const NOTHING: Tried = { text: "", opened: [], didNotHelp: [], chosen: {} }

const articlePart = (id: string) => `article:${id}`
const checkPart = (id: string) => `check:${id}`

export function fromDraft(draft: TicketDraft | undefined): Tried {
  if (!draft) return NOTHING
  const { about } = draft
  return {
    topic: draft.topic,
    text: draft.text ?? "",
    opened: draft.opened ?? [],
    didNotHelp: about?.articles ?? [],
    chosen: {},
    kept: draft.text
      ? [
          ...(about?.version ? ["version"] : []),
          ...(about?.articles ?? []).map(articlePart),
          ...(about?.checks ?? []).map((c) => checkPart(c.id)),
        ]
      : undefined,
  }
}

/** Everything that can go along with a letter besides its topic, each part with whether it does. */
export function partsOf(tried: Tried, version: string, checks: readonly TicketFinding[]): Part[] {
  const on = (id: string) => tried.chosen[id] ?? tried.kept?.includes(id) ?? true
  const part = (id: string, what: Part["what"]): Part => ({ id, on: on(id), what })
  return [
    ...(version ? [part("version", { version })] : []),
    ...tried.didNotHelp.slice(-MAX_ARTICLES).map((article) => part(articlePart(article), { article })),
    ...checks.slice(0, MAX_CHECKS).map((check) => part(checkPart(check.id), { check })),
  ]
}

export function aboutOf(parts: readonly Part[]): TicketAbout | undefined {
  const about: TicketAbout = {}
  for (const { on, what } of parts) {
    if (!on) continue
    if ("version" in what) about.version = what.version
    else if ("article" in what) about.articles = [...(about.articles ?? []), what.article]
    else about.checks = [...(about.checks ?? []), { id: what.check.id, result: what.check.result }]
  }
  return Object.keys(about).length > 0 ? about : undefined
}

export function draftOf(tried: Tried, parts: readonly Part[]): TicketDraft {
  if (!tried.text.trim() && tried.opened.length === 0 && tried.didNotHelp.length === 0) return {}
  return { topic: tried.topic, text: tried.text || undefined, opened: [...tried.opened], about: aboutOf(parts) }
}

const without = (list: readonly string[], id: string) => list.filter((x) => x !== id)

export const withOpened = (tried: Tried, id: string): Tried =>
  tried.opened.includes(id) ? tried : { ...tried, opened: [...tried.opened, id].slice(-200) }

export function withVerdict(tried: Tried, id: string, bad: boolean): Tried {
  const { [articlePart(id)]: _said, ...chosen } = tried.chosen
  const didNotHelp = without(tried.didNotHelp, id)
  return {
    ...tried,
    chosen: bad ? { ...chosen, [articlePart(id)]: true } : chosen,
    didNotHelp: bad ? [...didNotHelp, id] : didNotHelp,
  }
}

/** What was checked for one topic says nothing about another. */
export const withTopic = (tried: Tried, topic: Topic): Tried =>
  tried.topic === topic
    ? tried
    : {
        ...tried,
        topic,
        kept: undefined,
        chosen: Object.fromEntries(
          partsOf(tried, "-", [])
            .filter((p) => !p.on)
            .map((p) => [p.id, false]),
        ),
      }

export const titleOf = (articles: readonly TicketArticle[], id: string) =>
  articles.find((a) => a.id === id)?.title ?? id
