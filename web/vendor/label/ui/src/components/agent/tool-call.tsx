import { ChevronRight, CircleAlert, CircleCheck, Clock, LoaderCircle, Zap } from "lucide-react"
import { motion } from "motion/react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Collapse } from "../../motion/collapse"
import { spring } from "../../motion/tokens"
import { CodeBlock } from "../data-display/code-block"
import { toolJson, type ToolJsonLimits } from "./agent-format"

export type ToolCallStatus = "running" | "ok" | "error" | "waiting"

export interface ToolCallData {
  name: string
  status: ToolCallStatus
  summary?: string
  args?: unknown
  result?: unknown
  error?: string
  duration?: string
  defaultOpen?: boolean
}

const statusIcons = {
  running: <LoaderCircle aria-hidden className="text-agent motion-safe:animate-spin" />,
  ok: <CircleCheck aria-hidden className="text-ok" />,
  error: <CircleAlert aria-hidden className="text-danger" />,
  waiting: <Clock aria-hidden className="text-warn" />,
} as const

export interface ToolCallLabels {
  argsLabel: string
  resultLabel: string
  errorLabel: string
  statusLabels: Record<ToolCallStatus, string>
}

export const toolCallLabels: ToolCallLabels = {
  argsLabel: "Arguments",
  resultLabel: "Result",
  errorLabel: "Error",
  statusLabels: {
    running: "Running",
    ok: "Done",
    error: "Failed",
    waiting: "Waiting",
  },
}

export interface ToolCallProps extends Omit<ComponentProps<"div">, "children">, ToolCallData {
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  statusLabels?: Partial<Record<ToolCallStatus, string>>
  argsLabel?: string
  resultLabel?: string
  errorLabel?: string
  limits?: ToolJsonLimits
  maxLines?: number
  footer?: ReactNode
}

function ToolCall({
  name,
  status,
  summary,
  args,
  result,
  error,
  duration,
  open: openProp,
  defaultOpen = false,
  onOpenChange,
  statusLabels,
  argsLabel = toolCallLabels.argsLabel,
  resultLabel = toolCallLabels.resultLabel,
  errorLabel = toolCallLabels.errorLabel,
  limits,
  maxLines = 200,
  footer,
  className,
  ...props
}: ToolCallProps) {
  const [open, setOpen] = useControllable(openProp, defaultOpen, onOpenChange)
  const bodyId = useId()
  const statusLabel = statusLabels?.[status] ?? toolCallLabels.statusLabels[status]
  const argsText = open && args !== undefined ? toolJson(args, limits).text : ""
  const resultText = open && result !== undefined ? toolJson(result, limits).text : ""

  return (
    <div
      data-slot="tool-call"
      data-status={status}
      data-state={open ? "open" : "closed"}
      className={cn("min-w-0 overflow-hidden rounded-lg bg-surface inset-ring inset-ring-border", className)}
      {...props}
    >
      <button
        type="button"
        data-slot="tool-call-trigger"
        aria-expanded={open}
        aria-controls={bodyId}
        onClick={() => setOpen(!open)}
        className="flex min-h-7.5 w-full min-w-0 items-center gap-2 bg-background px-2.5 py-1 text-start text-xs outline-hidden not-disabled:hover:bg-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring [&_svg]:size-3.5 [&_svg]:shrink-0"
      >
        <Zap aria-hidden className="text-agent" />
        <span data-slot="tool-call-name" className="max-w-1/2 min-w-0 shrink-0 truncate font-mono" title={name}>
          {name}
        </span>
        <span
          data-slot="tool-call-summary"
          dir="auto"
          className="min-w-0 truncate text-muted-foreground"
          title={summary}
        >
          {summary}
        </span>
        <span aria-hidden className="flex-1" />
        {duration && <span className="shrink-0 text-muted-foreground tabular-nums">{duration}</span>}
        <span data-slot="tool-call-status" className="flex shrink-0 items-center" title={statusLabel}>
          {status !== "ok" && statusIcons[status]}
          <span className="sr-only">{statusLabel}</span>
        </span>
        <span aria-hidden className="ms-auto flex shrink-0 text-muted-foreground rtl:-scale-x-100">
          <motion.span initial={false} animate={{ rotate: open ? 90 : 0 }} transition={spring.ui} className="flex">
            <ChevronRight />
          </motion.span>
        </span>
      </button>
      <Collapse open={open} id={bodyId}>
        <div data-slot="tool-call-body" className="grid min-w-0 border-t border-border">
          {args !== undefined && (
            <CodeBlock
              code={argsText}
              label={argsLabel}
              title={result === undefined ? undefined : argsLabel}
              maxHeight="sm"
              maxLines={maxLines}
              wrap
              className="rounded-none inset-ring-0 [&_[data-slot=code-block-body]]:bg-surface"
            />
          )}
          {result !== undefined && (
            <CodeBlock
              code={resultText}
              label={resultLabel}
              title={resultLabel}
              maxHeight="sm"
              maxLines={maxLines}
              wrap
              className="rounded-none border-t border-border inset-ring-0 [&_[data-slot=code-block-body]]:bg-surface"
            />
          )}
          {error && (
            <p
              data-slot="tool-call-error"
              dir="auto"
              className="flex min-w-0 items-start gap-1.5 bg-danger-soft px-3 py-2 text-xs text-danger [overflow-wrap:anywhere] [&_svg]:mt-px [&_svg]:size-3.5 [&_svg]:shrink-0"
            >
              <CircleAlert aria-hidden />
              <span className="min-w-0 whitespace-pre-wrap">
                <span className="sr-only">{errorLabel}: </span>
                {error}
              </span>
            </p>
          )}
          {footer}
        </div>
      </Collapse>
    </div>
  )
}

export { ToolCall }
