import { Bot, CircleAlert, Info } from "lucide-react"
import { memo, useCallback, useEffect, useMemo, useRef, type ComponentProps, type ReactNode, type UIEvent } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { capItems } from "../../lib/caps"
import { isAtBottom, shortenText, strongSpans } from "./agent-format"
import { MarkdownView, type MarkdownHeading } from "./markdown/markdown-view"
import { ToolCall, type ToolCallData } from "./tool-call"

export type ChatRole = "you" | "agent" | "tool" | "notice" | "error"

export interface ChatMessage {
  id: string
  role: ChatRole
  text?: string
  tool?: ToolCallData
  time?: string
  /** What a message of "you" answers; stands muted over it. */
  about?: string
  /** Stands under the text of a message of "you", such as the files that came with it. */
  footer?: ReactNode
}

export interface ChatThreadLabels {
  label: string
  loadEarlierLabel: string
  typingLabel: string
  agentLabel: string
  youLabel: string
  clippedLabel: string
  codeLabel: string
  copyCodeLabel: string
  copiedCodeLabel: string
  codeMoreLines: (count: number) => string
}

export const chatThreadLabels: ChatThreadLabels = {
  label: "Conversation",
  loadEarlierLabel: "Load earlier messages",
  typingLabel: "Thinking",
  agentLabel: "Agent",
  youLabel: "You",
  clippedLabel: "message shortened",
  codeLabel: "Code",
  copyCodeLabel: "Copy",
  copiedCodeLabel: "Copied",
  codeMoreLines: (count) => (count === 1 ? "1 more line" : `${count} more lines`),
}

export interface ChatThreadProps extends Omit<ComponentProps<"div">, "children"> {
  messages: readonly ChatMessage[]
  label?: string
  maxMessages?: number
  maxTextLength?: number
  hasEarlier?: boolean
  onLoadEarlier?: () => void
  loadingEarlier?: boolean
  loadEarlierLabel?: string
  typing?: boolean
  typingLabel?: string
  agentLabel?: string
  youLabel?: string
  empty?: ReactNode
  clippedLabel?: string
  markdown?: boolean
  headingAs?: MarkdownHeading
  codeLabel?: string
  onCopyCode?: (code: string) => void
  copiedCode?: string
  copyCodeLabel?: string
  copiedCodeLabel?: string
  codeMoreLines?: (count: number) => string
}

interface AgentCode {
  headingAs: MarkdownHeading
  codeLabel: string
  onCopyCode?: (code: string) => void
  copiedCode?: string
  copyCodeLabel: string
  copiedCodeLabel: string
  codeMoreLines: (count: number) => string
}

interface MessageTextProps {
  text: string
  max: number
  clippedLabel: string
  emphasis?: boolean
}

function MessageText({ text, max, clippedLabel, emphasis = false }: MessageTextProps) {
  const { text: shown, clipped } = shortenText(text, max)
  const spans = emphasis ? strongSpans(shown) : [{ text: shown, strong: false, at: 0 }]
  return (
    <>
      {spans.map((span) =>
        span.strong ? (
          <strong key={span.at} className="font-semibold">
            {span.text}
          </strong>
        ) : (
          <span key={span.at}>{span.text}</span>
        ),
      )}
      {clipped && (
        <span data-slot="chat-message-clipped" className="text-muted-foreground">
          {"… "}
          {clippedLabel}
        </span>
      )}
    </>
  )
}

interface AgentTextProps {
  text: string
  max: number
  clippedLabel: string
  code: AgentCode
}

function AgentMarkdown({ text, max, clippedLabel, code }: AgentTextProps) {
  const { text: shown, clipped } = shortenText(text, max)
  return (
    <div className="grid min-w-0 gap-1">
      <MarkdownView
        text={shown}
        headingAs={code.headingAs}
        codeLabel={code.codeLabel}
        onCopyCode={code.onCopyCode}
        copiedCode={code.copiedCode}
        copyLabel={code.copyCodeLabel}
        copiedLabel={code.copiedCodeLabel}
        moreLines={code.codeMoreLines}
        className="max-w-none"
      />
      {clipped && (
        <span data-slot="chat-message-clipped" className="text-xs text-muted-foreground">
          {"… "}
          {clippedLabel}
        </span>
      )}
    </div>
  )
}

function AgentMark() {
  return (
    <span
      aria-hidden
      className="squircle grid size-7 shrink-0 place-items-center rounded-lg bg-agent text-agent-foreground [&_svg]:size-4"
    >
      <Bot />
    </span>
  )
}

const bubble = "min-w-0 text-sm whitespace-pre-wrap [overflow-wrap:anywhere]"

interface RowProps {
  message: ChatMessage
  max: number
  clippedLabel: string
  agentLabel: string
  youLabel: string
  markdown: boolean
  code: AgentCode
}

const MessageRow = memo(function MessageRow({
  message,
  max,
  clippedLabel,
  agentLabel,
  youLabel,
  markdown,
  code,
}: RowProps) {
  const text = message.text ?? ""
  const time = message.time && (
    <span className="text-2xs text-muted-foreground tabular-nums" dir="auto">
      {message.time}
    </span>
  )
  if (message.role === "tool" && message.tool) {
    return (
      <div data-slot="chat-message" data-role="tool" className="max-w-180 min-w-0 ps-9.5">
        <ToolCall {...message.tool} />
      </div>
    )
  }
  if (message.role === "you") {
    return (
      <div
        data-slot="chat-message"
        data-role="you"
        className="grid max-w-[min(45rem,85%)] min-w-0 justify-items-end gap-0.5 justify-self-end"
      >
        {message.about && (
          <p
            data-slot="chat-message-about"
            dir="auto"
            className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]"
          >
            {message.about}
          </p>
        )}
        <span className="sr-only">{youLabel}: </span>
        <div
          dir="auto"
          className={cn(bubble, "rounded-2xl rounded-ee-xs bg-primary px-3 py-2 text-primary-foreground")}
        >
          <MessageText text={text} max={max} clippedLabel={clippedLabel} />
        </div>
        {message.footer && (
          <div data-slot="chat-message-footer" className="mt-0.5 max-w-full min-w-0">
            {message.footer}
          </div>
        )}
        {time}
      </div>
    )
  }
  if (message.role === "notice" || message.role === "error") {
    const danger = message.role === "error"
    return (
      <div
        data-slot="chat-message"
        data-role={message.role}
        className={cn(
          "flex min-w-0 items-start gap-1.5 justify-self-center rounded-md px-2.5 py-1 text-xs [&_svg]:mt-px [&_svg]:size-3.5 [&_svg]:shrink-0",
          danger ? "bg-danger-soft text-danger" : "bg-muted text-muted-foreground",
        )}
      >
        {danger ? <CircleAlert aria-hidden /> : <Info aria-hidden />}
        <span dir="auto" className="min-w-0 whitespace-pre-wrap [overflow-wrap:anywhere]">
          <MessageText text={text} max={max} clippedLabel={clippedLabel} />
        </span>
      </div>
    )
  }
  return (
    <div data-slot="chat-message" data-role="agent" className="flex max-w-180 min-w-0 items-start gap-2.5">
      <AgentMark />
      <div className="grid min-w-0 gap-0.5 pt-1.25">
        <span className="sr-only">{agentLabel}: </span>
        {markdown ? (
          <div dir="auto" className="min-w-0 text-sm leading-normal [overflow-wrap:anywhere]">
            <AgentMarkdown text={text} max={max} clippedLabel={clippedLabel} code={code} />
          </div>
        ) : (
          <div dir="auto" className={cn(bubble, "leading-normal")}>
            <MessageText text={text} max={max} clippedLabel={clippedLabel} emphasis />
          </div>
        )}
        {time}
      </div>
    </div>
  )
})

function ChatThread({
  messages,
  label = chatThreadLabels.label,
  maxMessages = 200,
  maxTextLength = 20_000,
  hasEarlier = false,
  onLoadEarlier,
  loadingEarlier = false,
  loadEarlierLabel = chatThreadLabels.loadEarlierLabel,
  typing = false,
  typingLabel = chatThreadLabels.typingLabel,
  agentLabel = chatThreadLabels.agentLabel,
  youLabel = chatThreadLabels.youLabel,
  empty,
  clippedLabel = chatThreadLabels.clippedLabel,
  markdown = true,
  headingAs = "h3",
  codeLabel = chatThreadLabels.codeLabel,
  onCopyCode,
  copiedCode,
  copyCodeLabel = chatThreadLabels.copyCodeLabel,
  copiedCodeLabel = chatThreadLabels.copiedCodeLabel,
  codeMoreLines = chatThreadLabels.codeMoreLines,
  className,
  onScroll,
  ...props
}: ChatThreadProps) {
  const scrollRef = useRef<HTMLDivElement>(null)
  const stick = useRef(true)
  const { shown, hidden } = capItems(messages, maxMessages, 200)

  useEffect(() => {
    const element = scrollRef.current
    if (element && stick.current) element.scrollTop = element.scrollHeight
  })

  const handleScroll = (event: UIEvent<HTMLDivElement>) => {
    const element = event.currentTarget
    stick.current = isAtBottom(element.scrollTop, element.scrollHeight, element.clientHeight)
    onScroll?.(event)
  }

  const showEarlier = Boolean(onLoadEarlier) && (hasEarlier || hidden > 0)
  const copyCode = useRef(onCopyCode)
  useEffect(() => {
    copyCode.current = onCopyCode
  })
  const copyNow = useCallback((text: string) => copyCode.current?.(text), [])
  const copies = onCopyCode !== undefined
  const code = useMemo(
    () => ({
      headingAs,
      codeLabel,
      onCopyCode: copies ? copyNow : undefined,
      copiedCode,
      copyCodeLabel,
      copiedCodeLabel,
      codeMoreLines,
    }),
    [headingAs, codeLabel, copies, copyNow, copiedCode, copyCodeLabel, copiedCodeLabel, codeMoreLines],
  )

  return (
    <div
      ref={scrollRef}
      data-slot="chat-thread"
      role="region"
      aria-label={label}
      tabIndex={0}
      onScroll={handleScroll}
      className={cn(
        "min-h-0 min-w-0 overflow-y-auto outline-hidden [scrollbar-width:thin] focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring",
        className,
      )}
      {...props}
    >
      <div className="grid min-w-0 content-start gap-2.5 p-4.5">
        {showEarlier && (
          <Button
            data-slot="chat-thread-earlier"
            size="sm"
            variant="ghost"
            loading={loadingEarlier}
            onClick={onLoadEarlier}
            className="justify-self-center"
          >
            {loadEarlierLabel}
          </Button>
        )}
        {shown.length === 0 && !typing ? (
          empty && <div data-slot="chat-thread-empty">{empty}</div>
        ) : (
          <div role="log" aria-label={label} aria-live="polite" className="grid min-w-0 content-start gap-2.5">
            {shown.map((message) => (
              <MessageRow
                key={message.id}
                message={message}
                max={maxTextLength}
                clippedLabel={clippedLabel}
                agentLabel={agentLabel}
                youLabel={youLabel}
                markdown={markdown}
                code={code}
              />
            ))}
          </div>
        )}
        {typing && (
          <div data-slot="chat-thread-typing" className="flex min-w-0 items-center gap-2.5">
            <AgentMark />
            <span role="status" className="flex items-center gap-1">
              <span className="sr-only">{typingLabel}</span>
              {[0, 1, 2].map((dot) => (
                <span
                  key={dot}
                  aria-hidden
                  className="size-1.5 rounded-full bg-muted-foreground motion-safe:animate-pulse"
                />
              ))}
            </span>
          </div>
        )}
      </div>
    </div>
  )
}

export { ChatThread }
