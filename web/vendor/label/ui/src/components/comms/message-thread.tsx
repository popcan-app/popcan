import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { plainBody } from "./comms-format"
import { LoadMore } from "./load-more"

export type ThreadDirection = "in" | "out"

export interface ThreadMessage {
  id: string
  direction: ThreadDirection
  text: string
  sender?: string
  time?: string
  attachment?: ReactNode
  note?: ReactNode
}

export interface MessageThreadProps extends Omit<ComponentProps<"div">, "children"> {
  messages: readonly ThreadMessage[]
  label: string
  inLabel?: string
  outLabel?: string
  maxMessages?: number
  maxTextLength?: number
  clippedLabel?: string
  hasEarlier?: boolean
  onLoadEarlier?: () => void
  loadingEarlier?: boolean
  loadEarlierLabel?: string
  empty?: ReactNode
}

const ceiling = 500

export interface MessageThreadLabels {
  inLabel: string
  outLabel: string
  clippedLabel: string
  loadEarlierLabel: string
}

export const messageThreadLabels: MessageThreadLabels = {
  inLabel: "Them",
  outLabel: "You",
  clippedLabel: "Shortened",
  loadEarlierLabel: "Load earlier",
}

function MessageThread({
  messages,
  label,
  inLabel = messageThreadLabels.inLabel,
  outLabel = messageThreadLabels.outLabel,
  maxMessages = 200,
  maxTextLength = 4000,
  clippedLabel = messageThreadLabels.clippedLabel,
  hasEarlier = false,
  onLoadEarlier,
  loadingEarlier = false,
  loadEarlierLabel = messageThreadLabels.loadEarlierLabel,
  empty,
  className,
  ...props
}: MessageThreadProps) {
  const cap = Math.min(ceiling, Math.max(1, Math.floor(Number.isFinite(maxMessages) ? maxMessages : ceiling)))
  const shown = messages.slice(-cap)
  return (
    <div
      data-slot="message-thread"
      role="log"
      aria-label={label}
      className={cn("flex min-w-0 flex-col gap-1.5", className)}
      {...props}
    >
      <LoadMore hasMore={hasEarlier} onLoadMore={onLoadEarlier} loading={loadingEarlier} label={loadEarlierLabel} />
      {shown.length === 0 && empty ? (
        <div data-slot="message-thread-empty" className="min-w-0 py-6 text-center text-sm text-muted-foreground">
          {empty}
        </div>
      ) : null}
      {shown.map((message) => {
        const out = message.direction === "out"
        const body = plainBody(message.text, maxTextLength)
        return (
          <div
            key={message.id}
            data-slot="message-thread-item"
            data-direction={out ? "out" : "in"}
            className={cn("flex max-w-full min-w-0 flex-col gap-1.5", out ? "items-end" : "items-start")}
          >
            <div
              data-slot="message-thread-bubble"
              className={cn(
                "grid max-w-[min(26.25rem,78%)] min-w-0 gap-0.5 rounded-2xl px-3 pt-2 pb-1.5 text-sm",
                out
                  ? "rounded-ee-sm-plus bg-primary text-primary-foreground"
                  : "rounded-es-sm-plus bg-muted text-foreground",
              )}
            >
              <span className="sr-only">{`${out ? outLabel : inLabel}: `}</span>
              {message.sender && (
                <span
                  data-slot="message-thread-sender"
                  className={cn(
                    "min-w-0 truncate text-2xs",
                    out ? "text-primary-foreground/75" : "text-muted-foreground",
                  )}
                  dir="auto"
                  title={message.sender}
                >
                  {message.sender}
                </span>
              )}
              <p dir="auto" className="min-w-0 leading-normal whitespace-pre-wrap [overflow-wrap:anywhere]">
                {body.text}
                {body.truncated && <span className="opacity-75">{`… ${clippedLabel}`}</span>}
              </p>
              {message.time && (
                <time className="justify-self-end text-2xs tabular-nums opacity-65" dir="auto">
                  {message.time}
                </time>
              )}
            </div>
            {message.attachment && (
              <div data-slot="message-thread-attachment" className="max-w-[min(26.25rem,90%)] min-w-0">
                {message.attachment}
              </div>
            )}
            {message.note && (
              <div
                data-slot="message-thread-note"
                className="flex max-w-full min-w-0 items-center gap-1.5 text-xs text-agent [&_svg]:size-3.5 [&_svg]:shrink-0"
              >
                {message.note}
              </div>
            )}
          </div>
        )
      })}
    </div>
  )
}

export { MessageThread }
