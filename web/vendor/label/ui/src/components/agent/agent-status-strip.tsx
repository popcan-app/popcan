import { ListOrdered } from "lucide-react"
import { useId, type ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { InlineConfirm } from "../inline-confirm"
import { Meter } from "../meter"
import { StatusDot, type Status } from "../status-dot"
import { Switch } from "../switch"

export interface AgentStatusItem {
  label: string
  status: Status
  statusLabel: string
}

export interface AgentUsage {
  value: number
  max: number
  label: string
  valueText: string
}

export interface AgentStatusStripLabels {
  enabledLabel: string
  queueLabel: (count: number) => string
  stopLabel: string
  stopQuestion: string
  stopConfirmLabel: string
}

export const agentStatusStripLabels: AgentStatusStripLabels = {
  enabledLabel: "Agent",
  queueLabel: (count) => (count === 1 ? "1 queued" : `${count} queued`),
  stopLabel: "Stop",
  stopQuestion: "Stop the running task?",
  stopConfirmLabel: "Stop",
}

export interface AgentStatusStripProps extends Omit<ComponentProps<"div">, "children"> {
  enabled: boolean
  onEnabledChange: (enabled: boolean) => void
  enabledLabel?: string
  toggleDisabled?: boolean
  backend?: AgentStatusItem
  container?: AgentStatusItem
  queue?: number
  queueLabel?: (count: number) => string
  usage?: AgentUsage
  running?: boolean
  onStop?: () => void
  stopping?: boolean
  stopLabel?: string
  stopQuestion?: string
  stopConfirmLabel?: string
}

function safeQueue(count: number | undefined): number {
  if (count === undefined || !Number.isFinite(count) || count < 0) return 0
  return Math.floor(count)
}

function StatusItem({ item, slot }: { item: AgentStatusItem; slot: string }) {
  return (
    <span
      data-slot={slot}
      data-status={item.status}
      className="flex max-w-full min-w-0 items-center gap-1.5"
      title={`${item.label} · ${item.statusLabel}`}
    >
      <StatusDot status={item.status} label={null} />
      <span className="min-w-0 truncate" dir="auto">
        {item.label}
      </span>
      <span className="shrink-0 text-muted-foreground">{item.statusLabel}</span>
    </span>
  )
}

function AgentStatusStrip({
  enabled,
  onEnabledChange,
  enabledLabel = agentStatusStripLabels.enabledLabel,
  toggleDisabled = false,
  backend,
  container,
  queue,
  queueLabel = agentStatusStripLabels.queueLabel,
  usage,
  running = false,
  onStop,
  stopping = false,
  stopLabel = agentStatusStripLabels.stopLabel,
  stopQuestion = agentStatusStripLabels.stopQuestion,
  stopConfirmLabel = agentStatusStripLabels.stopConfirmLabel,
  className,
  ...props
}: AgentStatusStripProps) {
  const switchId = useId()
  const queued = safeQueue(queue)
  return (
    <div
      data-slot="agent-status-strip"
      data-state={enabled ? "on" : "off"}
      role="group"
      aria-label={enabledLabel}
      className={cn(
        "flex min-h-10 min-w-0 flex-wrap items-center gap-x-4 gap-y-1.5 rounded-lg bg-surface px-3 py-1.5 text-xs shadow-raise",
        className,
      )}
      {...props}
    >
      <span className="flex shrink-0 items-center gap-2">
        <Switch id={switchId} checked={enabled} onCheckedChange={onEnabledChange} disabled={toggleDisabled} />
        <label htmlFor={switchId} className="text-sm font-medium">
          {enabledLabel}
        </label>
      </span>
      {backend && <StatusItem item={backend} slot="agent-status-backend" />}
      {container && <StatusItem item={container} slot="agent-status-container" />}
      {queue !== undefined && (
        <span
          data-slot="agent-status-queue"
          className="flex shrink-0 items-center gap-1 text-muted-foreground tabular-nums [&_svg]:size-3.5"
        >
          <ListOrdered aria-hidden />
          {queueLabel(queued)}
        </span>
      )}
      {usage && (
        <span data-slot="agent-status-usage" className="flex min-w-0 items-center gap-2">
          <Meter
            value={usage.value}
            max={usage.max}
            label={usage.label}
            valueText={usage.valueText}
            tone="agent"
            thresholds={{ warn: 0.8, danger: 1 }}
            className="w-20"
          />
          <span className="min-w-0 truncate tabular-nums" title={usage.valueText}>
            {usage.valueText}
          </span>
        </span>
      )}
      {running && onStop && (
        <InlineConfirm
          className="ms-auto"
          label={stopLabel}
          question={stopQuestion}
          confirmLabel={stopConfirmLabel}
          confirming={stopping}
          onConfirm={onStop}
        />
      )}
    </div>
  )
}

export { AgentStatusStrip }
