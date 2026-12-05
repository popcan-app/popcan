import { Check } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { stepStates } from "./auth"

export interface AuthStep {
  id: string
  label: string
  description?: ReactNode
}

export interface AuthStepsProps extends Omit<ComponentProps<"ol">, "children"> {
  steps: readonly AuthStep[]
  current: number
  label?: string
  completeLabel?: string
  currentLabel?: string
  orientation?: "vertical" | "horizontal"
}

export interface AuthStepsLabels {
  label: string
  completeLabel: string
  currentLabel: string
}

export const authStepsLabels: AuthStepsLabels = {
  label: "Progress",
  completeLabel: "Done",
  currentLabel: "Current step",
}

function AuthSteps({
  steps,
  current,
  label = authStepsLabels.label,
  completeLabel = authStepsLabels.completeLabel,
  currentLabel = authStepsLabels.currentLabel,
  orientation = "vertical",
  className,
  ...props
}: AuthStepsProps) {
  const states = stepStates(steps.length, current)
  return (
    <ol
      data-slot="auth-steps"
      data-orientation={orientation}
      aria-label={label}
      className={cn(
        "min-w-0",
        orientation === "vertical" ? "grid gap-1" : "flex flex-wrap items-start gap-x-4 gap-y-2",
        className,
      )}
      {...props}
    >
      {steps.map((step, index) => {
        const state = states[index] ?? "upcoming"
        return (
          <li
            key={step.id}
            data-slot="auth-step"
            data-state={state}
            aria-current={state === "current" ? "step" : undefined}
            className={cn(
              "flex min-w-0 items-start gap-2.5 rounded-lg px-2 py-1.5",
              orientation === "horizontal" && "flex-1 basis-32",
              state === "current" && "bg-selected",
            )}
          >
            <span
              aria-hidden
              className={cn(
                "grid size-6 shrink-0 place-items-center rounded-full text-xs font-semibold tabular-nums [&_svg]:size-3.5",
                state === "complete" && "bg-ok-soft text-ok",
                state === "current" && "bg-primary text-primary-foreground",
                state === "upcoming" && "bg-muted text-muted-foreground",
              )}
            >
              {state === "complete" ? <Check strokeWidth={3} /> : index + 1}
            </span>
            <span className="grid min-w-0 flex-1 gap-0.5 pt-0.5">
              <span className="flex min-w-0 flex-wrap items-baseline gap-x-2">
                <span
                  className={cn(
                    "min-w-0 text-sm [overflow-wrap:anywhere]",
                    state === "current" ? "font-semibold" : "font-medium",
                    state === "upcoming" && "text-muted-foreground",
                  )}
                  dir="auto"
                >
                  {step.label}
                </span>
                {state === "complete" && <span className="shrink-0 text-xs text-ok">{completeLabel}</span>}
                {state === "current" && <span className="sr-only">{currentLabel}</span>}
              </span>
              {step.description && (
                <span className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">
                  {step.description}
                </span>
              )}
            </span>
          </li>
        )
      })}
    </ol>
  )
}

export interface SetupStepsLabels {
  label: string
}

export const setupStepsLabels: SetupStepsLabels = {
  label: "Setup progress",
}

export type SetupStepsProps = AuthStepsProps

function SetupSteps({ label = setupStepsLabels.label, ...props }: SetupStepsProps) {
  return <AuthSteps data-flow="setup" label={label} {...props} />
}

export interface RecoverStepsLabels {
  label: string
}

export const recoverStepsLabels: RecoverStepsLabels = {
  label: "Recovery progress",
}

export type RecoverStepsProps = AuthStepsProps

function RecoverSteps({ label = recoverStepsLabels.label, ...props }: RecoverStepsProps) {
  return <AuthSteps data-flow="recover" label={label} {...props} />
}

export { AuthSteps, RecoverSteps, SetupSteps }
