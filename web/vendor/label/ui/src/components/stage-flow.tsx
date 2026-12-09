import type { ComponentProps, ReactNode } from "react"
import { cn } from "../lib/utils"

export type StageTone = "neutral" | "primary" | "agent" | "ok" | "warn" | "danger"

const labelTones: Record<StageTone, string> = {
  neutral: "text-muted-foreground",
  primary: "text-primary",
  agent: "text-agent",
  ok: "text-ok",
  warn: "text-warn",
  danger: "text-danger",
}

export interface StageFlowStage {
  id: string
  label: string
  value: ReactNode
  description?: ReactNode
  tone?: StageTone
}

export interface StageFlowProps extends Omit<ComponentProps<"ol">, "children"> {
  stages: readonly StageFlowStage[]
  current?: number
  label?: string
  numbered?: boolean
}

export interface StageFlowLabels {
  label: string
}

export const stageFlowLabels: StageFlowLabels = {
  label: "Stages",
}

function StageFlow({
  stages,
  current,
  label = stageFlowLabels.label,
  numbered = true,
  className,
  ...props
}: StageFlowProps) {
  if (stages.length === 0) return null
  return (
    <ol
      data-slot="stage-flow"
      aria-label={label}
      className={cn("grid min-w-0 grid-cols-[repeat(auto-fit,minmax(min(12rem,100%),1fr))] gap-3", className)}
      {...props}
    >
      {stages.map((stage, index) => {
        const here = index === current
        const tone = stage.tone ?? "neutral"
        const heading = numbered ? `${index + 1} · ${stage.label}` : stage.label
        return (
          <li
            key={stage.id}
            data-slot="stage-flow-stage"
            data-tone={tone}
            data-current={here || undefined}
            aria-current={here ? "step" : undefined}
            className={cn(
              "squircle grid min-w-0 content-start gap-2 rounded-xl bg-surface p-4 inset-ring",
              here ? "inset-ring-primary/40" : "inset-ring-border",
            )}
          >
            <span
              data-slot="stage-flow-label"
              dir="auto"
              title={heading}
              className={cn("min-w-0 truncate text-xs font-medium", labelTones[tone])}
            >
              {heading}
            </span>
            <span
              data-slot="stage-flow-value"
              dir="auto"
              className="min-w-0 text-2xl leading-tight font-semibold tracking-tight [overflow-wrap:anywhere] tabular-nums"
            >
              {stage.value}
            </span>
            {stage.description && (
              <span
                data-slot="stage-flow-description"
                dir="auto"
                className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]"
              >
                {stage.description}
              </span>
            )}
          </li>
        )
      })}
    </ol>
  )
}

export { StageFlow }
