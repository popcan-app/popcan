import { Bot, Hand } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { frameRatio } from "../device/device-state"
import type { AppState } from "./app-state"

export type LiveScreenAction = "take" | "give-back" | "close" | "turn-on"

export function liveScreenAction(state: AppState, agentWaiting: boolean): LiveScreenAction | null {
  if (state === "installing") return null
  if (state === "off") return "turn-on"
  if (state === "you") return agentWaiting ? "give-back" : "close"
  return "take"
}

export interface LiveScreenLabels {
  screen: (app: string) => string
  status: Record<AppState, string>
  agentWaits: string
  take: Record<Exclude<AppState, "you" | "off" | "installing">, string>
  giveBack: string
  close: string
  turnOn: string
}

export const liveScreenLabels: LiveScreenLabels = {
  screen: (app) => `Screen of ${app}`,
  status: {
    "needs-you": "The agent waits for your answer",
    you: "You are using this app",
    agent: "The agent is using this app",
    next: "The agent opens it next",
    installing: "Installing",
    ready: "This is how you left it",
    off: "It can't run or notify you",
  },
  agentWaits: "You are using this app, the agent waits",
  take: {
    "needs-you": "Open it myself",
    agent: "Take over",
    next: "Use it now",
    ready: "Use the app",
  },
  giveBack: "Give it back",
  close: "Close",
  turnOn: "Turn on",
}

const frames: Record<AppState, string> = {
  "needs-you": "bg-warn",
  you: "bg-primary",
  agent: "bg-agent",
  next: "bg-border",
  installing: "bg-border",
  ready: "bg-border",
  off: "bg-muted",
}

const dimmed = new Set<AppState>(["next", "ready", "off", "installing"])

export interface LiveScreenProps extends Omit<ComponentProps<"section">, "title"> {
  app: string
  state: AppState
  agentWaiting?: boolean
  status?: ReactNode
  aspectRatio?: number
  overlay?: ReactNode
  controls?: ReactNode
  onAction?: (action: LiveScreenAction) => void
  pending?: boolean
  disabledReason?: ReactNode
  labels?: Partial<LiveScreenLabels>
}

function LiveScreen({
  app,
  state,
  agentWaiting = false,
  status,
  aspectRatio,
  overlay,
  controls,
  onAction,
  pending = false,
  disabledReason,
  labels: labelOverrides,
  className,
  children,
  ...props
}: LiveScreenProps) {
  const labels = { ...liveScreenLabels, ...labelOverrides }
  const reasonId = useId()
  const action = liveScreenAction(state, agentWaiting)
  const ratio = frameRatio({ kind: "phone", aspectRatio })
  const text = status ?? (state === "you" && agentWaiting ? labels.agentWaits : labels.status[state])
  const actionLabel =
    action === "give-back"
      ? labels.giveBack
      : action === "close"
        ? labels.close
        : action === "turn-on"
          ? labels.turnOn
          : state === "needs-you" || state === "agent" || state === "next"
            ? labels.take[state]
            : labels.take.ready
  const byAgent = state === "agent" || state === "needs-you"
  return (
    <section
      data-slot="live-screen"
      data-state={state}
      aria-label={labels.screen(app)}
      className={cn("grid w-full min-w-0 content-start gap-3", ratio > 1 ? "max-w-xl" : "max-w-84", className)}
      {...props}
    >
      <div
        data-slot="live-screen-frame"
        className={cn("rounded-4xl p-2 transition-colors duration-200", frames[state])}
      >
        <div
          data-slot="live-screen-glass"
          className={cn(
            "relative isolate w-full overflow-hidden rounded-[calc(var(--radius-4xl)-0.5rem)] bg-stage [&>img]:size-full [&>img]:object-contain [&>video]:size-full [&>video]:object-contain",
            dimmed.has(state) && !overlay && "opacity-60",
          )}
          style={{ aspectRatio: ratio }}
        >
          {children}
          {overlay}
        </div>
      </div>
      <div data-slot="live-screen-bar" className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-2">
        {(byAgent || state === "you") && (
          <span
            aria-hidden
            className={cn(
              "grid size-6.5 shrink-0 place-items-center rounded-full [&_svg]:size-3.5",
              byAgent ? "bg-agent text-agent-foreground" : "bg-primary text-primary-foreground",
            )}
          >
            {byAgent ? <Bot /> : <Hand />}
          </span>
        )}
        <span
          aria-live="polite"
          className="min-w-0 flex-1 basis-28 text-sm leading-snug font-medium [overflow-wrap:anywhere]"
        >
          {text}
        </span>
        {action && onAction && (
          <Button
            size="lg"
            variant={action === "give-back" ? "agent" : action === "close" ? "secondary" : "primary"}
            loading={pending}
            disabled={Boolean(disabledReason)}
            aria-describedby={disabledReason ? reasonId : undefined}
            onClick={() => onAction(action)}
            className="px-3 text-sm"
          >
            {action === "take" && !pending && <Hand aria-hidden />}
            <span className="truncate">{actionLabel}</span>
          </Button>
        )}
        {disabledReason && (
          <p id={reasonId} className="min-w-0 basis-full text-xs text-muted-foreground [overflow-wrap:anywhere]">
            {disabledReason}
          </p>
        )}
      </div>
      {controls && (
        <div data-slot="live-screen-controls" className="flex min-w-0 justify-center">
          {controls}
        </div>
      )}
    </section>
  )
}

export interface AgentPointerLabels {
  label: string
}

export const agentPointerLabels: AgentPointerLabels = { label: "Agent" }

export interface AgentPointerProps extends Omit<ComponentProps<"span">, "children"> {
  x: number
  y: number
  label?: string
}

const share = (value: number) => `${Number.isFinite(value) ? Math.min(1, Math.max(0, value)) * 100 : 50}%`

function AgentPointer({ x, y, label = agentPointerLabels.label, className, style, ...props }: AgentPointerProps) {
  return (
    <span
      data-slot="agent-pointer"
      aria-hidden
      className={cn("pointer-events-none absolute z-10", className)}
      style={{ ...style, left: share(x), top: share(y) }}
      {...props}
    >
      <svg width="22" height="24" viewBox="0 0 26 28" className="animate-live-pulse fill-agent stroke-agent-foreground">
        <path d="M3 2l19 11-8.500 2.200L9 24z" strokeWidth="2.500" strokeLinejoin="round" />
      </svg>
      <span
        className={cn(
          "absolute top-5 rounded-full bg-agent px-2 py-0.5 text-2xs font-semibold whitespace-nowrap text-agent-foreground",
          x > 0.6 ? "right-2" : "left-4",
        )}
      >
        {label}
      </span>
    </span>
  )
}

export { AgentPointer, LiveScreen }
