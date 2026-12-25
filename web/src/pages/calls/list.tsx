import {
  Button,
  Chip,
  cn,
  ContactAvatar,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Empty,
  IconButton,
  Input,
  LoadError,
  LoadMore,
  Skeleton,
} from "@popcan/ui"
import {
  Ban,
  Hash,
  ListFilter,
  PhoneIncoming,
  PhoneMissed,
  PhoneOff,
  PhoneOutgoing,
  Search,
  TriangleAlert,
  Voicemail,
  X,
  type LucideIcon,
} from "lucide-react"
import type { ReactNode } from "react"
import type { CallWait, ConversationRow, NumbersLine } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { useNarrow } from "../../lib/use-narrow"
import { shortLabel } from "../numbers/numbers-model"
import { OnLine, Soft, span, touch, touchIcon } from "./bits"
import {
  avatarName,
  filters,
  rowText,
  rowTime,
  shortFilters,
  talkName,
  waitTitle,
  type Filter,
  type RowText,
  type WaitView,
} from "./recent-model"

const rowIcons: Record<NonNullable<RowText["icon"]>, LucideIcon> = {
  in: PhoneIncoming,
  out: PhoneOutgoing,
  missed: PhoneMissed,
  voicemail: Voicemail,
  blocked: Ban,
  failed: PhoneOff,
  number: Hash,
  voice: Hash,
  alert: TriangleAlert,
  "put-aside": Ban,
}

const tall =
  "relative max-md:min-h-8 max-md:px-3 max-md:text-sm max-md:before:absolute max-md:before:-inset-y-1.5 max-md:before:inset-x-0"

const rowClass =
  "group/row flex w-full min-w-0 items-center gap-3 rounded-xl px-2.5 py-2.5 text-start hover:bg-hover focus-visible:-outline-offset-2 aria-[current=true]:bg-selected"

function TalkRow({
  row,
  plain,
  now,
  line,
  open,
  onOpen,
}: {
  row: ConversationRow
  plain: boolean
  now: number
  line: NumbersLine | undefined
  open: boolean
  onOpen: () => void
}) {
  const { icon, alarm, text } = rowText(row, plain)
  const Icon = icon && rowIcons[icon]
  const unread = row.unread > 0
  return (
    <li className="min-w-0">
      <button type="button" aria-current={open ? "true" : undefined} onClick={onOpen} className={rowClass}>
        <span className="relative shrink-0">
          <ContactAvatar name={avatarName(row)} seed={row.peer} size="lg" className={cn(row.blocked && "opacity-50")} />
          {unread && (
            <span className="absolute -end-0.5 -top-0.5 size-2.75 rounded-full bg-primary ring-2 ring-background">
              <span className="sr-only">{t("callsp.recent.unread")}</span>
            </span>
          )}
        </span>
        <span className="grid min-w-0 flex-1 gap-0.5">
          <span className="flex min-w-0 items-baseline gap-2">
            <span
              dir="auto"
              className={cn("min-w-0 flex-1 truncate text-sm", unread ? "font-semibold" : "font-medium")}
            >
              {talkName(row)}
            </span>
            <span className="shrink-0 text-2xs text-muted-foreground tabular-nums">{rowTime(row.event.at, now)}</span>
          </span>
          <span className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
            {Icon && <Icon aria-hidden className={cn("size-3.5 shrink-0", alarm && "text-danger")} />}
            <span dir="auto" className={cn("min-w-0 flex-1 truncate", unread && "text-foreground")}>
              {text}
            </span>
            <OnLine
              line={line}
              className="group-hover/row:bg-transparent group-aria-[current=true]/row:bg-transparent"
            />
          </span>
        </span>
      </button>
    </li>
  )
}

export interface ShownWait {
  wait: CallWait
  view: WaitView
}

function WaitRow({
  wait,
  view,
  line,
  now,
  open,
  onOpen,
}: ShownWait & { line: string; now: number; open: boolean; onOpen: () => void }) {
  const live = ["ringing", "listening", "in", "taken"].includes(view.phase)
  const waiting = !live && view.left > 0 && view.phase !== "sent"
  const whose =
    wait.for === "owner"
      ? t("callsp.wait.row.you", { line })
      : wait.site
        ? t("callsp.wait.row.site", { site: wait.site, line })
        : t("callsp.wait.row.task", { line })
  const time = live
    ? view.phase === "ringing" || !view.live
      ? ""
      : span((now - view.live.at) / 1000)
    : view.left > 0
      ? span(view.left)
      : ""
  return (
    <li className="min-w-0">
      <button type="button" aria-current={open ? "true" : undefined} onClick={onOpen} className={rowClass}>
        <span
          aria-hidden
          className={cn(
            "grid size-9 shrink-0 place-items-center rounded-full",
            live ? "bg-ok-soft text-ok" : "bg-primary-soft text-primary",
          )}
        >
          <PhoneIncoming className={cn("size-4", (live || waiting) && "animate-live-pulse")} />
        </span>
        <span className="grid min-w-0 flex-1 gap-0.5">
          <span className="flex min-w-0 items-baseline gap-2">
            <span className="min-w-0 flex-1 truncate text-sm font-medium">{waitTitle(view.phase)}</span>
            <span className="shrink-0 text-xs font-medium tabular-nums">{time}</span>
          </span>
          <span className="truncate text-xs text-muted-foreground">{whose}</span>
        </span>
      </button>
    </li>
  )
}

export interface TalkListProps {
  state: "ready" | "loading" | "error"
  rows: readonly ConversationRow[]
  waits: readonly ShownWait[]
  lines: readonly NumbersLine[]
  now: number
  serverNow: number
  isOpen: (row: ConversationRow) => boolean
  openWait?: string
  onOpen: (row: ConversationRow) => void
  onOpenWait: (id: string) => void
  filter: Filter
  onFilter: (filter: Filter) => void
  line: string
  onLine: (line: string) => void
  query: string
  onQuery: (query: string) => void
  onRetry: () => void
  onMore?: () => void
  loadingMore: boolean
  top?: ReactNode
}

const loadingWidths = [60, 45, 70, 52, 64, 40, 58]

const name = (f: Filter) => t(`callsp.recent.filter.${f}`)

export function TalkList(props: TalkListProps) {
  const { state, rows, waits, lines, now, filter, onFilter, line, onLine, query, onQuery, onMore } = props
  const narrow = useNarrow()
  const lineOf = (id: string) => lines.find((l) => l.id === id)
  const lineName = (id: string) => {
    const l = lineOf(id)
    return l ? shortLabel(l) : id
  }
  const plain = filter === "all" && !query.trim()
  const chosen = [
    ...(filter !== "all" && (narrow || !shortFilters.includes(filter))
      ? [{ id: "filter", label: name(filter), clear: () => onFilter("all") }]
      : []),
    ...(line ? [{ id: "line", label: lineName(line), clear: () => onLine("") }] : []),
  ]
  const menu = (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <IconButton label={t("callsp.recent.more")} className={touchIcon}>
          <ListFilter aria-hidden />
        </IconButton>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuLabel>{t("callsp.recent.show")}</DropdownMenuLabel>
        <DropdownMenuRadioGroup value={filter} onValueChange={(v) => onFilter(filters.find((f) => f === v) ?? "all")}>
          {filters.map((f) => (
            <DropdownMenuRadioItem key={f} value={f}>
              {name(f)}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
        {lines.length > 1 && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuLabel>{t("callsp.trunk.field.line")}</DropdownMenuLabel>
            <DropdownMenuRadioGroup value={line || "all"} onValueChange={(v) => onLine(v === "all" ? "" : v)}>
              <DropdownMenuRadioItem value="all">{t("callsp.recent.allLines")}</DropdownMenuRadioItem>
              {lines.map((l) => (
                <DropdownMenuRadioItem key={l.id} value={l.id}>
                  {shortLabel(l)}
                </DropdownMenuRadioItem>
              ))}
            </DropdownMenuRadioGroup>
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  )
  const chips =
    chosen.length > 0
      ? chosen.map((c) => (
          <Chip
            key={c.id}
            pressed
            aria-label={t("callsp.recent.filter.remove", { name: c.label })}
            className={tall}
            onClick={c.clear}
          >
            <span className="truncate">{c.label}</span>
            <X aria-hidden />
          </Chip>
        ))
      : shortFilters.map((f) => (
          <Chip
            key={f}
            pressed={filter === f}
            className={cn("bg-transparent aria-pressed:bg-selected aria-pressed:text-foreground", tall)}
            onClick={() => onFilter(f)}
          >
            {name(f)}
          </Chip>
        ))
  return (
    <div className="flex h-full min-h-0 min-w-0 flex-col">
      <h2 className="sr-only">{t("inbox.calls.tabs.recent")}</h2>
      <div className="grid shrink-0 gap-2.5 px-3 pt-3 pb-2">
        {props.top}
        <div className="flex min-w-0 items-center gap-1.5">
          <Input
            type="search"
            aria-label={t("callsp.recent.search.label")}
            placeholder={t("callsp.recent.search.placeholder")}
            maxLength={100}
            start={<Search aria-hidden />}
            value={query}
            onChange={(e) => onQuery(e.target.value)}
            className={cn("flex-1", touch)}
          />
          {narrow && menu}
        </div>
        {(!narrow || chosen.length > 0) && (
          <div className="flex min-w-0 items-center gap-1">
            <div role="group" aria-label={t("callsp.recent.show")} className="flex min-w-0 flex-1 flex-wrap gap-1">
              {chips}
            </div>
            {!narrow && menu}
          </div>
        )}
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto px-1.5 pb-3 [scrollbar-width:thin]">
        {waits.length > 0 && (
          <ul aria-label={t("callsp.recent.waits")} className="mb-1.5 grid gap-px border-b border-border pb-1.5">
            {waits.map(({ wait, view }) => (
              <WaitRow
                key={wait.id}
                wait={wait}
                view={view}
                line={lineName(wait.line)}
                now={props.serverNow}
                open={props.openWait === wait.id}
                onOpen={() => props.onOpenWait(wait.id)}
              />
            ))}
          </ul>
        )}
        {state === "loading" && (
          <div role="status" aria-label={t("app.loading")} className="grid gap-px">
            {loadingWidths.map((width) => (
              <div key={width} className="flex items-center gap-3 px-2.5 py-2.5">
                <Skeleton className="size-9 shrink-0 rounded-full" />
                <div className="grid flex-1 gap-2">
                  <Skeleton className="h-3" style={{ width: `${width}%` }} />
                  <Skeleton className="h-2.5 w-4/5" />
                </div>
              </div>
            ))}
          </div>
        )}
        {state === "error" && (
          <LoadError
            {...kitProps.loadError}
            className="m-1.5 max-md:[&_button]:min-h-11"
            title={t("callsp.recent.error.title")}
            description={t("callsp.recent.error.description")}
            onRetry={props.onRetry}
          />
        )}
        {state === "ready" && rows.length > 0 && (
          <ul aria-label={t("callsp.recent.list")} className="grid gap-px">
            {rows.map((row) => (
              <TalkRow
                key={`${row.line} ${row.peer}`}
                row={row}
                plain={plain}
                now={now}
                line={row.line === lines[0]?.id ? undefined : lineOf(row.line)}
                open={props.isOpen(row)}
                onOpen={() => props.onOpen(row)}
              />
            ))}
          </ul>
        )}
        {state === "ready" && rows.length === 0 && (
          <Empty
            title={query.trim() ? t("callsp.recent.none.title") : t("callsp.recent.noMatch.title")}
            description={query.trim() ? t("callsp.recent.none.description") : t("callsp.recent.noMatch.description")}
            action={
              (!plain || line) && (
                <Soft
                  className="mt-2"
                  onClick={() => {
                    onFilter("all")
                    onLine("")
                    onQuery("")
                  }}
                >
                  {t("callsp.recent.showAll")}
                </Soft>
              )
            }
          />
        )}
        {state === "ready" && (
          <LoadMore
            {...kitProps.loadMore}
            className="max-md:[&_button]:min-h-11"
            hasMore={onMore !== undefined}
            onLoadMore={onMore}
            loading={props.loadingMore}
          />
        )}
      </div>
    </div>
  )
}

export function NothingYet({
  lines,
  top,
  onNew,
  onWait,
  onNumbers,
}: {
  lines: readonly NumbersLine[]
  top?: ReactNode
  onNew?: () => void
  onWait?: () => void
  onNumbers: () => void
}) {
  const none = lines.length === 0
  return (
    <div className="flex h-full min-w-0 flex-col overflow-y-auto px-3 pt-3 pb-10">
      {top}
      <div className="mx-auto grid w-full max-w-128 min-w-0 content-start gap-6 px-1 pt-21 pb-8 max-md:pt-7">
        <div className="grid gap-2.5">
          <h2 className="text-3xl leading-tight font-medium tracking-tight text-balance">
            {none ? t("callsp.recent.noLine.title") : t("callsp.recent.empty.title")}
          </h2>
          <p className="text-md leading-relaxed text-pretty text-muted-foreground">
            {none ? t("callsp.recent.noLine.description") : t("callsp.recent.empty.description")}
          </p>
        </div>
        {none ? (
          <>
            <Button variant="neutral" size="lg" className={cn("justify-self-start", touch)} onClick={onNumbers}>
              {t("callsp.recent.noLine.action")}
            </Button>
            <p className="text-xs text-pretty text-muted-foreground">{t("callsp.recent.noLine.note")}</p>
          </>
        ) : (
          <>
            <dl className="grid w-full min-w-0 divide-y divide-border border-y border-border">
              {lines.map((l) => (
                <div key={l.id} className="flex min-h-11 min-w-0 items-center justify-between gap-6">
                  <dt dir="auto" className="min-w-0 truncate text-sm text-muted-foreground">
                    {l.label || shortLabel(l)}
                  </dt>
                  <dd dir="ltr" className="min-w-0 font-mono text-sm tabular-nums [overflow-wrap:anywhere]">
                    {l.number}
                  </dd>
                </div>
              ))}
            </dl>
            <div className="flex flex-wrap gap-2">
              {onNew && (
                <Button variant="neutral" size="lg" className={touch} onClick={onNew}>
                  {t("callsp.talk.newAction")}
                </Button>
              )}
              {onWait && (
                <Button variant="ghost" size="lg" className={touch} onClick={onWait}>
                  {t("callsp.wait.action")}
                </Button>
              )}
            </div>
          </>
        )}
      </div>
    </div>
  )
}
