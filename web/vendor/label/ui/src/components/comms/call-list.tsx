import { Ban, Bot, Phone, PhoneIncoming, PhoneMissed, PhoneOutgoing } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { IconButton } from "../button"
import { Empty } from "../empty"
import { LoadError } from "../load-error"
import { Skeleton } from "../skeleton"
import { formatDuration, previewText } from "./comms-format"
import { ContactAvatar } from "./contact-avatar"
import { LoadMore } from "./load-more"

export type CallDirection = "incoming" | "outgoing" | "missed" | "blocked"

export interface CallEntry {
  id: string
  name: string
  number?: string
  direction: CallDirection
  time: string
  dateTime?: string
  durationSeconds?: number
  line?: ReactNode
  device?: string
  seed?: string
  note?: string
  voicemail?: ReactNode
}

const directionStyles: Record<CallDirection, { icon: ReactNode; className: string }> = {
  incoming: { icon: <PhoneIncoming />, className: "text-ok" },
  outgoing: { icon: <PhoneOutgoing />, className: "text-primary" },
  missed: { icon: <PhoneMissed />, className: "text-danger" },
  blocked: { icon: <Ban />, className: "text-muted-foreground" },
}

export interface CallListLabels {
  emptyTitle: string
  loadingLabel: string
  callBackLabel: (name: string) => string
  directionLabels: Record<CallDirection, string>
}

export const callListLabels: CallListLabels = {
  emptyTitle: "No calls",
  loadingLabel: "Loading",
  callBackLabel: (name) => `Call ${name}`,
  directionLabels: {
    incoming: "Incoming",
    outgoing: "Outgoing",
    missed: "Missed",
    blocked: "Blocked",
  },
}

const phoneIcon = <Phone />

export type CallListState = "ready" | "loading" | "error"

export type CallNoteVariant = "box" | "line"

export interface CallListProps extends Omit<ComponentProps<"div">, "children" | "onSelect"> {
  label: string
  calls: readonly CallEntry[]
  onSelect?: (id: string) => void
  onCallBack?: (id: string) => void
  showAvatars?: boolean
  noteVariant?: CallNoteVariant
  state?: CallListState
  error?: ReactNode
  onRetry?: () => void
  emptyTitle?: ReactNode
  emptyDescription?: ReactNode
  hasMore?: boolean
  onLoadMore?: () => void
  loadingMore?: boolean
  loadMoreLabel?: string
  summary?: string
  directionLabels?: Partial<Record<CallDirection, string>>
  callBackLabel?: (name: string) => string
  loadingLabel?: string
  maxItems?: number
}

export function callMeta(
  call: Pick<CallEntry, "number" | "direction" | "durationSeconds" | "device">,
  labels: Record<CallDirection, string>,
): string {
  const parts = [labels[call.direction]]
  if (call.durationSeconds !== undefined && call.durationSeconds > 0) parts.push(formatDuration(call.durationSeconds))
  const device = call.device ? previewText(call.device, 100) : ""
  if (device) parts.push(device)
  return parts.join(" · ")
}

function CallRow({
  call,
  labels,
  onSelect,
  onCallBack,
  callBackLabel,
  showAvatar,
  noteVariant,
}: {
  call: CallEntry
  labels: Record<CallDirection, string>
  onSelect?: (id: string) => void
  onCallBack?: (id: string) => void
  callBackLabel: (name: string) => string
  showAvatar: boolean
  noteVariant: CallNoteVariant
}) {
  const style = directionStyles[call.direction]
  const number = call.number ? previewText(call.number, 64) : ""
  const named = previewText(call.name, 200)
  const name = named || number
  const known = named !== "" && named !== number
  const nameClass = cn("min-w-0 truncate text-start text-sm font-medium", call.direction === "missed" && "text-danger")
  return (
    <li
      data-slot="call-list-item"
      data-direction={call.direction}
      className={cn(
        "relative grid min-h-13 min-w-0 items-center gap-x-2.5 px-3 py-2",
        showAvatar ? "grid-cols-[auto_auto_minmax(0,1fr)_auto]" : "grid-cols-[auto_minmax(0,1fr)_auto]",
        call.line && "py-2.5",
        onSelect &&
          "hover:bg-hover has-[[data-slot=call-list-name]:focus-visible]:outline-2 has-[[data-slot=call-list-name]:focus-visible]:-outline-offset-2 has-[[data-slot=call-list-name]:focus-visible]:outline-ring",
      )}
    >
      <span
        aria-hidden
        title={labels[call.direction]}
        className={cn("grid size-5 shrink-0 place-items-center [&_svg]:size-3.5", style.className)}
      >
        {style.icon}
      </span>
      {showAvatar && <ContactAvatar name={known ? named : ""} seed={call.seed ?? (number || name)} />}
      <div className="grid min-w-0 leading-snug">
        {onSelect ? (
          <button
            type="button"
            data-slot="call-list-name"
            dir="auto"
            title={name}
            onClick={() => onSelect(call.id)}
            className={cn(nameClass, "outline-hidden after:absolute after:inset-0 after:content-['']")}
          >
            {name}
          </button>
        ) : (
          <span data-slot="call-list-name" dir="auto" title={name} className={nameClass}>
            {name}
          </span>
        )}
        <div className="flex min-w-0 items-center gap-1 text-2xs text-muted-foreground">
          {number && number !== name && (
            <>
              <span dir="ltr" className="min-w-0 truncate font-mono tabular-nums" title={number}>
                {number}
              </span>
              <span aria-hidden>·</span>
            </>
          )}
          <span data-slot="call-list-direction" className="min-w-0 truncate tabular-nums">
            {callMeta(call, labels)}
          </span>
        </div>
        {call.note && noteVariant === "box" && (
          <p
            data-slot="call-list-note"
            data-variant="box"
            dir="auto"
            className="mt-1 flex min-w-0 items-start gap-1.25 rounded-md bg-agent-soft px-2 py-1.25 text-2xs leading-snug text-agent [overflow-wrap:anywhere] [&_svg]:mt-px [&_svg]:size-3.5 [&_svg]:shrink-0"
          >
            <Bot aria-hidden />
            <span className="min-w-0 text-foreground">{previewText(call.note, 500)}</span>
          </p>
        )}
      </div>
      <div className={cn("flex min-w-0 shrink-0 items-center gap-2.5", !call.line && "self-start pt-0.5")}>
        {call.line && <span className="flex max-w-35 min-w-0 items-center">{call.line}</span>}
        <time dateTime={call.dateTime} className="text-2xs whitespace-nowrap text-muted-foreground tabular-nums">
          {call.time}
        </time>
        {onCallBack && call.direction !== "blocked" && (
          <IconButton
            size="sm"
            label={callBackLabel(name)}
            onClick={() => onCallBack(call.id)}
            className="relative z-10 -my-0.5"
          >
            {phoneIcon}
          </IconButton>
        )}
      </div>
      {call.voicemail && (
        <div className={cn("relative z-10 col-end-[-1] mt-2 min-w-0", showAvatar ? "col-start-3" : "col-start-2")}>
          {call.voicemail}
        </div>
      )}
      {call.note && noteVariant === "line" && (
        <p
          data-slot="call-list-note"
          data-variant="line"
          dir="auto"
          className={cn(
            "col-end-[-1] mt-2 flex min-w-0 items-center gap-1.5 text-xs text-agent [overflow-wrap:anywhere] [&_svg]:size-3.5 [&_svg]:shrink-0",
            showAvatar ? "col-start-3" : "col-start-2",
          )}
        >
          <Bot aria-hidden />
          <span className="min-w-0">{previewText(call.note, 500)}</span>
        </p>
      )}
    </li>
  )
}

function CallList({
  label,
  calls,
  onSelect,
  onCallBack,
  showAvatars = true,
  noteVariant = "box",
  state = "ready",
  error,
  onRetry,
  emptyTitle = callListLabels.emptyTitle,
  emptyDescription,
  hasMore = false,
  onLoadMore,
  loadingMore = false,
  loadMoreLabel,
  summary,
  directionLabels,
  callBackLabel = callListLabels.callBackLabel,
  loadingLabel = callListLabels.loadingLabel,
  maxItems = 200,
  className,
  ...props
}: CallListProps) {
  const labels = { ...callListLabels.directionLabels, ...directionLabels }
  const shown = calls.slice(0, Math.max(0, Math.floor(maxItems)))
  return (
    <div
      data-slot="call-list"
      data-state={state}
      aria-busy={state === "loading" || loadingMore || undefined}
      className={cn("grid min-w-0 content-start", className)}
      {...props}
    >
      {state === "loading" ? (
        <div role="status" aria-label={loadingLabel} className="grid divide-y divide-border">
          {[0, 1, 2].map((row) => (
            <div key={row} className="flex min-h-13 items-center gap-2.5 px-3 py-2">
              <Skeleton className="size-7.5 rounded-full" />
              <div className="grid flex-1 gap-1.5">
                <Skeleton className="w-2/5" />
                <Skeleton className="h-3 w-1/4" />
              </div>
            </div>
          ))}
        </div>
      ) : state === "error" ? (
        <LoadError description={error} onRetry={onRetry} />
      ) : shown.length === 0 ? (
        <Empty icon={phoneIcon} title={emptyTitle} description={emptyDescription} />
      ) : (
        <>
          <ul aria-label={label} className="grid min-w-0 divide-y divide-border">
            {shown.map((call) => (
              <CallRow
                key={call.id}
                call={call}
                labels={labels}
                onSelect={onSelect}
                onCallBack={onCallBack}
                callBackLabel={callBackLabel}
                showAvatar={showAvatars}
                noteVariant={noteVariant}
              />
            ))}
          </ul>
          <LoadMore
            hasMore={hasMore}
            onLoadMore={onLoadMore}
            loading={loadingMore}
            label={loadMoreLabel}
            summary={summary}
          />
        </>
      )}
    </div>
  )
}

export { CallList }
