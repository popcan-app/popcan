import { cn, TextButton } from "@popcan/ui"
import { ChevronRight } from "lucide-react"
import { createContext, use, type ReactNode } from "react"
import type { InboxItem } from "../../api/api.gen"
import { t } from "../../i18n"
import { when } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useNarrow } from "../../lib/use-narrow"
import { chatPath } from "../addresses"
import { spokenCode } from "../repair-model"
import { limitsPath } from "../settings/send-limits-model"
import { skillPath } from "../skills-model"
import { taskPath } from "../tasks-model"
import { Facts, Link, Mark, OutcomeLine, Press } from "./bits"
import { kindOf, waitsUntil, type Settled } from "./request"
import type { Problem } from "./use-request"

export type RequestSize = "inline" | "brief" | "card" | "page"

/** What stands at the end of an ended request on its page. */
export const Closing = createContext<ReactNode>(null)

/** While the owner writes something else, no answer of a question calls out. */
export const Quiet = createContext(false)

function PathLink({ path, children }: { path: string; children: string }) {
  return (
    <button
      type="button"
      onClick={() => navigate(path)}
      className="inline-flex min-w-0 items-center gap-0.5 rounded-sm text-start text-muted-foreground hover:text-foreground max-md:-my-1.5 max-md:min-h-11"
    >
      <span dir="auto" className="min-w-0 [overflow-wrap:anywhere]">
        {children}
      </span>
      <ChevronRight aria-hidden className="size-3.5 shrink-0 rtl:-scale-x-100" />
    </button>
  )
}

function Origin({ item }: { item: InboxItem }) {
  const task = item.taskId ? taskPath(item.taskId) : item.chat ? chatPath(item.chat) : undefined
  const named = Boolean(item.task)
  return (
    <>
      {task ? (
        <PathLink path={task}>{item.task || t(item.taskId ? "inbox.openTask" : "inbox.openChat")}</PathLink>
      ) : (
        named && <span className="min-w-0 text-muted-foreground [overflow-wrap:anywhere]">{item.task}</span>
      )}
      {item.taskId && item.chat && <PathLink path={chatPath(item.chat)}>{t("inbox.openChat")}</PathLink>}
      {item.skill && <PathLink path={skillPath(item.skill)}>{t("inbox.openSkill")}</PathLink>}
    </>
  )
}

export function Head({
  item,
  title,
  who,
  size,
  now,
  place,
}: {
  item?: InboxItem
  title: string
  who: string
  size: RequestSize
  now: number
  place?: string
}) {
  const where = place && (
    <p className="min-w-0 font-mono text-xs text-muted-foreground [overflow-wrap:anywhere]">
      <bdi>{place}</bdi>
    </p>
  )
  if (item && (size === "card" || size === "brief") && ["choose", "form"].includes(kindOf(item)))
    return (
      <header className="grid min-w-0 gap-1">
        <p className="flex min-w-0 items-baseline justify-between gap-3 text-xs text-muted-foreground">
          <bdi className="min-w-0 [overflow-wrap:anywhere]">{t("cards.ask.asks", { who })}</bdi>
          <span className="shrink-0 tabular-nums">{when(item.createdAt, now)}</span>
        </p>
        <h3 dir="auto" className="min-w-0 text-base font-medium [overflow-wrap:anywhere]">
          {title}
        </h3>
        {where}
      </header>
    )
  const by = [who, item && when(item.createdAt, now)].filter(Boolean).join(", ")
  if (size === "inline") return where
  if (size === "page")
    return (
      <header className="grid min-w-0 gap-5">
        <div className="flex min-w-0 items-center gap-2.5 text-sm">
          {item && <Mark item={item} />}
          <div className="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-2">
            <span dir="auto" className="min-w-0 [overflow-wrap:anywhere]">
              {who}
            </span>
            {item && <Origin item={item} />}
          </div>
          {item && (
            <span className="shrink-0 text-xs text-muted-foreground tabular-nums">{when(item.createdAt, now)}</span>
          )}
        </div>
        <div className="grid min-w-0 gap-1">
          <h2
            dir="auto"
            className="min-w-0 text-2xl leading-tight font-medium tracking-tight text-balance [overflow-wrap:anywhere]"
          >
            {title}
          </h2>
          {where}
        </div>
      </header>
    )
  return (
    <header className="flex min-w-0 items-start gap-3">
      {item && size === "card" && <Mark item={item} />}
      <div className="grid min-w-0 flex-1 gap-0.5">
        <h3 dir="auto" className="min-w-0 text-title font-medium tracking-tight [overflow-wrap:anywhere]">
          {title}
        </h3>
        <p dir="auto" className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">
          {by}
        </p>
        {where}
      </div>
    </header>
  )
}

export interface Yes {
  label: string
  onClick: () => void
  danger?: boolean
  disabled?: boolean
  /** The refusal is the filled first button */
  careful?: boolean
  /** An answer to a question, which stands last; none while a press on an option is the answer */
  answers?: "sends" | "taps"
}

export interface ShellProps {
  size: RequestSize
  head: ReactNode
  settled: Settled | undefined
  acted: boolean
  busy: boolean
  problem: Problem | undefined
  yes: Yes
  no: { label: string; onClick: () => void }
  expiresAt?: number
  now: number
  voice?: string
  extend?: () => void
  /** What was given for always, with the way to take it back */
  always?: string
  /** Stays after the answer: what it was about */
  lead?: ReactNode
  /** Goes with the question */
  children?: ReactNode
  effect?: ReactNode
  after?: ReactNode
}

export function Shell(p: ShellProps) {
  const closing = use(Closing)
  const quiet = use(Quiet)
  const narrow = useNarrow()
  const { size, settled, yes, no } = p
  const page = size === "page"
  const waiting = !settled
  const wide = cn(yes.answers ? "max-md:w-full" : "max-md:flex-1", !page && "md:min-h-8")
  const { answers } = yes
  const act = (
    <Press
      key="yes"
      variant={yes.danger ? (quiet ? "danger-ghost" : "danger") : yes.careful || quiet ? "ghost" : "neutral"}
      size={page ? "lg" : "md"}
      disabled={p.busy || yes.disabled}
      onClick={yes.onClick}
      className={cn(wide, yes.danger && "shadow-none")}
    >
      <span dir="auto" className="min-w-0 truncate">
        {yes.label}
      </span>
    </Press>
  )
  const refuse = (
    <Press
      key="no"
      variant={yes.careful && !quiet ? "neutral" : "ghost"}
      size={page ? "lg" : "md"}
      disabled={p.busy}
      onClick={no.onClick}
      className={wide}
    >
      {no.label}
    </Press>
  )
  const ends = page && settled && settled.outcome !== "sending"
  return (
    <div className={cn("grid min-w-0", page ? "gap-6" : size === "card" ? "gap-4" : "gap-2.5")}>
      {p.head}
      {p.lead}
      {waiting && p.children}
      {waiting && p.effect && (
        <p dir="auto" className={cn("min-w-0 text-muted-foreground", page ? "max-w-140 text-base" : "text-sm")}>
          {p.effect}
        </p>
      )}
      {waiting && p.after}
      <div
        className={cn(
          "grid min-w-0 gap-3",
          page && "border-t border-border pt-5",
          page &&
            waiting &&
            "sticky bottom-0 z-10 bg-surface pb-5 before:pointer-events-none before:absolute before:inset-x-0 before:-top-6 before:h-6 before:bg-linear-to-t before:from-surface before:to-transparent max-md:pt-4 max-md:pb-4",
        )}
      >
        {settled ? (
          <div className="flex min-w-0 flex-wrap items-start justify-between gap-x-4 gap-y-3">
            <div className="min-w-0 flex-1 basis-60">
              <OutcomeLine settled={settled} big={page} focus={p.acted} />
            </div>
            {ends && !narrow && closing && <div className="-my-1 ms-auto shrink-0">{closing}</div>}
          </div>
        ) : (
          p.problem && <OutcomeLine settled={p.problem} big={page} />
        )}
        {settled?.given && settled.given.length > 0 && (
          <div className="ps-6">
            <Facts rows={settled.given} stacked />
          </div>
        )}
        {waiting && (
          <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-3 max-md:gap-y-0.5">
            <div className="flex min-w-0 flex-wrap items-center gap-2 max-md:w-full">
              {answers === "taps" ? refuse : yes.careful || (answers && !narrow) ? [refuse, act] : [act, refuse]}
            </div>
            <p
              className={cn(
                "flex min-w-0 flex-wrap items-center gap-x-2.5 text-xs text-muted-foreground md:ms-auto",
                p.extend ? "max-md:-mb-3.5" : "max-md:pt-2",
              )}
            >
              {p.voice && (
                <span className="max-md:w-full max-md:pt-2">{t("requests.voice", { code: spokenCode(p.voice) })}</span>
              )}
              {p.expiresAt ? <span className="tabular-nums">{waitsUntil(p.expiresAt, p.now)}</span> : null}
              {p.extend && <Link onClick={p.extend}>{t("requests.more.time")}</Link>}
            </p>
          </div>
        )}
        {settled?.outcome === "answered" && p.always && (
          <p className="min-w-0 ps-6 text-sm text-muted-foreground">
            {p.always} <TextButton onClick={() => navigate(limitsPath)}>{t("requests.always.changeLink")}</TextButton>
          </p>
        )}
        {settled?.leads && (
          <div className="ps-6">
            <Link onClick={() => navigate(settled.leads!.path)}>{settled.leads.label}</Link>
          </div>
        )}
        {ends && narrow && closing && <div className="border-t border-border pt-2 *:-ms-2.75">{closing}</div>}
      </div>
    </div>
  )
}
