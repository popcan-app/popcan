import {
  Ban,
  PhoneIncoming,
  PhoneMissed,
  PhoneOff,
  PhoneOutgoing,
  TriangleAlert,
  Voicemail,
  type LucideIcon,
} from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { CopyButton } from "../data-display/copy-button"
import { MoreMenu, type MoreMenuItem } from "../more-menu"
import { Tag } from "../tag"
import { TextButton } from "../text-button"
import { formatDuration, plainBody, previewText } from "./comms-format"
import { LoadMore } from "./load-more"

export type TalkCallKind = "in" | "out" | "missed" | "voicemail" | "blocked" | "failed"

export interface TalkMessage {
  type: "message"
  id: string
  direction: "in" | "out"
  text: string
  time: string
  state?: "sending" | "failed" | "partial"
  /** A code found in the text, shown large under it with a button to copy it. */
  code?: string
  /** Why it stands here, such as "Blocked as likely spam". */
  note?: ReactNode
}

export interface TalkCall {
  type: "call"
  id: string
  kind: TalkCallKind
  time: string
  seconds?: number
  fresh?: boolean
  note?: ReactNode
  /** Digits that were heard in the call. */
  code?: string
}

export type TalkItem = TalkMessage | TalkCall

export interface TalkDay {
  id: string
  label: string
  items: readonly TalkItem[]
}

export interface TalkTimelineLabels {
  you: string
  they: string
  sending: string
  failed: string
  partial: string
  retry: string
  retryAll: string
  copyCode: string
  copied: string
  fresh: string
  length: (duration: string) => string
  callBack: string
  callAgain: string
  more: (kind: string, time: string) => string
  loadEarlier: string
  clipped: string
  kinds: Record<TalkCallKind, string>
}

export const talkTimelineLabels: TalkTimelineLabels = {
  you: "You",
  they: "They",
  sending: "Sending",
  failed: "Not sent",
  partial: "Only a part was sent",
  retry: "Send again",
  retryAll: "Send it all again",
  copyCode: "Copy the code",
  copied: "Copied",
  fresh: "New",
  length: (duration) => `Length ${duration}`,
  callBack: "Call back",
  callAgain: "Call again",
  more: (kind, time) => `More for ${kind}, ${time}`,
  loadEarlier: "Load earlier",
  clipped: "Shortened",
  kinds: {
    in: "Incoming call",
    out: "Outgoing call",
    missed: "Missed call",
    voicemail: "Voicemail",
    blocked: "Blocked call",
    failed: "Call failed",
  },
}

const callIcons: Record<TalkCallKind, LucideIcon> = {
  in: PhoneIncoming,
  out: PhoneOutgoing,
  missed: PhoneMissed,
  voicemail: Voicemail,
  blocked: Ban,
  failed: PhoneOff,
}

const answerable: ReadonlySet<TalkCallKind> = new Set(["missed", "failed", "voicemail"])

function Code({
  code,
  copied,
  onCopy,
  labels,
}: {
  code: string
  copied: boolean
  onCopy?: () => void
  labels: TalkTimelineLabels
}) {
  return (
    <span data-slot="talk-code" className="inline-flex max-w-full min-w-0 items-center gap-1.5">
      <span dir="ltr" className="min-w-0 font-mono text-2xl font-medium tabular-nums [overflow-wrap:anywhere]">
        {previewText(code, 40)}
      </span>
      {onCopy && (
        <CopyButton copied={copied} copyLabel={labels.copyCode} copiedLabel={labels.copied} onClick={onCopy} />
      )}
    </span>
  )
}

interface ItemProps<Item> {
  item: Item
  labels: TalkTimelineLabels
  copied: boolean
  onCopy?: () => void
}

function MessageItem({ item, labels, copied, onCopy, onRetry }: ItemProps<TalkMessage> & { onRetry?: () => void }) {
  const out = item.direction === "out"
  const { state } = item
  const body = plainBody(item.text, 4000)
  return (
    <div
      data-slot="talk-message"
      data-direction={item.direction}
      data-state={state}
      className={cn("grid min-w-0 gap-1", out ? "justify-items-end" : "justify-items-start")}
    >
      <div className={cn("flex max-w-[88%] min-w-0 items-end gap-2 md:max-w-[74%]", out && "flex-row-reverse")}>
        <div
          className={cn(
            "min-w-0 rounded-3xl px-3.5 py-2 text-base leading-snug [overflow-wrap:anywhere]",
            out ? "rounded-ee-sm bg-primary-soft" : "rounded-es-sm bg-surface-2",
          )}
        >
          <span className="sr-only">{`${out ? labels.you : labels.they}: `}</span>
          <p dir="auto" className="whitespace-pre-wrap">
            {body.text}
            {body.truncated && <span className="text-muted-foreground">{`… ${labels.clipped}`}</span>}
          </p>
        </div>
        <span className="shrink-0 pb-1 text-2xs text-muted-foreground tabular-nums">{item.time}</span>
      </div>
      {item.code && (
        <div className="px-3.5 pt-1">
          <Code code={item.code} copied={copied} onCopy={onCopy} labels={labels} />
        </div>
      )}
      {item.note && <div className="px-3.5 text-xs text-muted-foreground [overflow-wrap:anywhere]">{item.note}</div>}
      <div
        role="status"
        className="flex max-w-full min-w-0 flex-wrap items-center gap-1.5 px-1 text-xs text-muted-foreground empty:hidden"
      >
        {state === "sending" && labels.sending}
        {(state === "failed" || state === "partial") && (
          <>
            <TriangleAlert aria-hidden className="size-3.5 shrink-0 text-danger" />
            <span className="font-medium text-danger">{state === "partial" ? labels.partial : labels.failed}</span>
            {onRetry && (
              <TextButton onClick={onRetry}>{state === "partial" ? labels.retryAll : labels.retry}</TextButton>
            )}
          </>
        )}
      </div>
    </div>
  )
}

function CallItem({
  item,
  labels,
  copied,
  onCopy,
  onCall,
  menu,
  children,
}: ItemProps<TalkCall> & { onCall?: () => void; menu?: readonly MoreMenuItem[]; children?: ReactNode }) {
  const Icon = callIcons[item.kind]
  const bad = item.kind === "missed" || item.kind === "failed"
  const kind = labels.kinds[item.kind]
  const length = item.seconds === undefined ? "" : formatDuration(item.seconds)
  return (
    <div data-slot="talk-call" data-kind={item.kind} className="grid min-w-0 gap-2.5 px-3.5 py-0.5">
      <div className="flex min-w-0 items-start gap-3">
        <span aria-hidden className="grid h-6 w-6 shrink-0 place-items-center md:w-9">
          <Icon className={cn("size-4", bad ? "text-danger" : "text-muted-foreground")} />
        </span>
        <div className="grid min-w-0 flex-1 gap-0.5 pt-0.5">
          <div className="flex min-w-0 flex-wrap items-center gap-x-2 text-sm">
            <span className="font-medium">{kind}</span>
            {item.fresh && (
              <Tag size="sm" tone="primary">
                {labels.fresh}
              </Tag>
            )}
            {length && (
              <span className="text-muted-foreground tabular-nums">
                <span aria-hidden>{length}</span>
                <span className="sr-only">{labels.length(length)}</span>
              </span>
            )}
            {onCall && answerable.has(item.kind) && (
              <TextButton onClick={onCall}>{item.kind === "failed" ? labels.callAgain : labels.callBack}</TextButton>
            )}
          </div>
          {item.note && (
            <div className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">{item.note}</div>
          )}
        </div>
        <span className="shrink-0 pt-1 text-2xs text-muted-foreground tabular-nums">{item.time}</span>
        {menu && menu.length > 0 && <MoreMenu label={labels.more(kind, item.time)} items={menu} />}
      </div>
      {(item.code || children) && (
        <div className="grid min-w-0 gap-3 md:ps-12">
          {item.code && <Code code={item.code} copied={copied} onCopy={onCopy} labels={labels} />}
          {children}
        </div>
      )}
    </div>
  )
}

function tight(items: readonly TalkItem[], index: number): boolean {
  const item = items[index]
  const before = items[index - 1]
  return (
    before?.type === "message" &&
    item?.type === "message" &&
    before.direction === item.direction &&
    !before.state &&
    !before.code &&
    !before.note
  )
}

export interface TalkTimelineProps extends Omit<ComponentProps<"div">, "children" | "onCopy"> {
  /** Oldest first, with labels such as "Today" that the host has made. */
  days: readonly TalkDay[]
  onRetry?: (message: TalkMessage) => void
  onCopyCode?: (id: string, code: string) => void
  /** The item whose code has just been copied. */
  copiedId?: string
  onCall?: (call: TalkCall) => void
  callMenu?: (call: TalkCall) => readonly MoreMenuItem[]
  /** The recording and the text of a call. */
  renderCall?: (call: TalkCall) => ReactNode
  hasEarlier?: boolean
  onLoadEarlier?: () => void
  loadingEarlier?: boolean
  headingAs?: "h2" | "h3" | "h4"
  labels?: Partial<TalkTimelineLabels>
}

function TalkTimeline({
  days,
  onRetry,
  onCopyCode,
  copiedId,
  onCall,
  callMenu,
  renderCall,
  hasEarlier = false,
  onLoadEarlier,
  loadingEarlier = false,
  headingAs: Heading = "h3",
  labels: own,
  className,
  ...props
}: TalkTimelineProps) {
  const base = useId()
  const labels = { ...talkTimelineLabels, ...own }
  return (
    <div data-slot="talk-timeline" className={cn("grid min-w-0 gap-7", className)} {...props}>
      <LoadMore hasMore={hasEarlier} onLoadMore={onLoadEarlier} loading={loadingEarlier} label={labels.loadEarlier} />
      {days.map((day) => (
        <section key={day.id} aria-labelledby={`${base}-${day.id}`} className="min-w-0">
          <Heading id={`${base}-${day.id}`} className="pb-4 text-center text-xs font-medium text-muted-foreground">
            {day.label}
          </Heading>
          <ol className="min-w-0">
            {day.items.map((item, index) => {
              const { code } = item
              const shared = {
                labels,
                copied: copiedId === item.id,
                onCopy: code && onCopyCode ? () => onCopyCode(item.id, code) : undefined,
              }
              return (
                <li
                  key={item.id}
                  data-item={item.id}
                  className={cn("min-w-0 scroll-mt-10", index > 0 && (tight(day.items, index) ? "mt-1" : "mt-4"))}
                >
                  {item.type === "message" ? (
                    <MessageItem item={item} {...shared} onRetry={onRetry && (() => onRetry(item))} />
                  ) : (
                    <CallItem item={item} {...shared} onCall={onCall && (() => onCall(item))} menu={callMenu?.(item)}>
                      {renderCall?.(item)}
                    </CallItem>
                  )}
                </li>
              )
            })}
          </ol>
        </section>
      ))}
    </div>
  )
}

export { TalkTimeline }
