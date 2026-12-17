import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { SegmentedControl, SegmentedControlItem } from "../segmented-control"
import { TextButton } from "../text-button"

export interface AccessOption {
  value: string
  label: string
  description?: string
  disabled?: boolean
}

export type AgentAccess = "allow" | "ask" | "never"

export interface AppAccessRowLabels {
  inherited: string
  chosen: string
  reset: string
}

export const appAccessRowLabels: AppAccessRowLabels = {
  inherited: "Same as your other apps",
  chosen: "You chose this",
  reset: "Undo",
}

export interface AppAccessRowProps extends Omit<ComponentProps<"div">, "children" | "onChange"> {
  label: string
  description?: ReactNode
  options?: readonly AccessOption[]
  value?: string
  onValueChange?: (value: string) => void
  inherited?: boolean
  onReset?: () => void
  pending?: boolean
  disabledReason?: ReactNode
  error?: ReactNode
  layout?: "row" | "stacked"
  control?: ReactNode
  labels?: Partial<AppAccessRowLabels>
}

const noOptions: readonly AccessOption[] = []

function AppAccessRow({
  label,
  description,
  options = noOptions,
  value,
  onValueChange,
  inherited = false,
  onReset,
  pending = false,
  disabledReason,
  error,
  layout = "row",
  control,
  labels: labelOverrides,
  className,
  ...props
}: AppAccessRowProps) {
  const labels = { ...appAccessRowLabels, ...labelOverrides }
  const base = useId()
  const noteId = `${base}-note`
  const errorId = `${base}-error`
  const effect = options.find((option) => option.value === value)?.description
  const stacked = layout === "stacked"
  const blocked = Boolean(disabledReason)
  return (
    <div
      data-slot="access-row"
      data-inherited={inherited || undefined}
      aria-busy={pending || undefined}
      className={cn(
        "@container/access-row min-w-0 border-t border-border py-2.5 first:border-t-0 first:pt-0.5 last:pb-0.5",
        className,
      )}
      {...props}
    >
      <div
        className={cn(
          "flex min-w-0 gap-x-4 gap-y-2",
          stacked
            ? "flex-col"
            : "flex-col @md/access-row:flex-row @md/access-row:items-center @md/access-row:justify-between",
        )}
      >
        <div className="grid min-w-0 flex-1 gap-0.5 leading-snug">
          <span className="min-w-0 text-sm font-medium [overflow-wrap:anywhere]" dir="auto">
            {label}
          </span>
          <span id={noteId} className="grid min-w-0 gap-0.5 text-xs text-muted-foreground [overflow-wrap:anywhere]">
            {description && <span dir="auto">{description}</span>}
            {effect && <span dir="auto">{effect}</span>}
            {disabledReason ? (
              <span data-slot="access-row-reason">{disabledReason}</span>
            ) : inherited ? (
              <span data-slot="access-row-inherited">{labels.inherited}</span>
            ) : onReset ? (
              <span data-slot="access-row-chosen" className="flex min-w-0 flex-wrap gap-x-1.5">
                {labels.chosen}
                <TextButton
                  className="min-h-4 font-medium"
                  aria-label={`${labels.reset}: ${label}`}
                  disabled={pending}
                  onClick={onReset}
                >
                  {labels.reset}
                </TextButton>
              </span>
            ) : null}
          </span>
        </div>
        {control ?? (
          <SegmentedControl
            aria-label={label}
            aria-describedby={error ? `${noteId} ${errorId}` : noteId}
            value={value ?? ""}
            onValueChange={pending ? undefined : onValueChange}
            disabled={blocked}
            className={cn("w-full", !stacked && "@md/access-row:w-auto")}
          >
            {options.map((option) => (
              <SegmentedControlItem
                key={option.value}
                value={option.value}
                disabled={option.disabled}
                className={cn("min-h-7 flex-auto", !stacked && "@md/access-row:min-h-6")}
              >
                {option.label}
              </SegmentedControlItem>
            ))}
          </SegmentedControl>
        )}
      </div>
      <p
        id={errorId}
        aria-live="polite"
        className="mt-1 min-w-0 text-xs text-danger [overflow-wrap:anywhere] empty:hidden"
      >
        {error}
      </p>
    </div>
  )
}

export interface AgentAccessRowLabels extends AppAccessRowLabels {
  levels: Record<AgentAccess, string>
}

export const agentAccessRowLabels: AgentAccessRowLabels = {
  ...appAccessRowLabels,
  levels: { allow: "Allow", ask: "Ask me", never: "Never" },
}

export interface AgentAccessRowProps extends Omit<
  AppAccessRowProps,
  "options" | "value" | "onValueChange" | "labels" | "control"
> {
  value: AgentAccess | undefined
  onValueChange: (value: AgentAccess) => void
  levels?: readonly AgentAccess[]
  labels?: Partial<AgentAccessRowLabels>
}

const allLevels: readonly AgentAccess[] = ["allow", "ask", "never"]

function AgentAccessRow({
  value,
  onValueChange,
  levels = allLevels,
  labels: labelOverrides,
  ...props
}: AgentAccessRowProps) {
  const labels = { ...agentAccessRowLabels, ...labelOverrides }
  return (
    <AppAccessRow
      {...props}
      labels={labels}
      value={value}
      options={levels.map((level) => ({ value: level, label: labels.levels[level] }))}
      onValueChange={(next) => {
        const level = levels.find((item) => item === next)
        if (level) onValueChange(level)
      }}
    />
  )
}

export { AppAccessRow, AgentAccessRow }
