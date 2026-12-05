import { Plus, Trash2 } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button, IconButton } from "../button"
import { Input } from "../input"
import { maxVariableName, variableProblems, type VariableEntry, type VariableProblem } from "./auth"

export interface VariablesFormProps extends Omit<ComponentProps<"form">, "onSubmit" | "children"> {
  variables: readonly VariableEntry[]
  onVariablesChange: (variables: VariableEntry[]) => void
  onAdd: () => void
  onSubmit?: (variables: readonly VariableEntry[]) => void
  maxVariables?: number
  pending?: boolean
  disabled?: boolean
  error?: ReactNode
  empty?: ReactNode
  nameLabel?: string
  valueLabel?: string
  addLabel?: string
  saveLabel?: string
  limitLabel?: (max: number) => string
  removeLabel?: (name: string, index: number) => string
  problemLabel?: (problem: VariableProblem) => string
}

const problemText: Record<VariableProblem, string> = {
  empty: "Give it a name",
  invalid: "Use capital letters, digits and underscores, starting with a letter",
  duplicate: "Another variable has this name",
}

function defaultProblem(problem: VariableProblem) {
  return problemText[problem]
}

function defaultRemove(name: string, index: number) {
  return name === "" ? `Remove variable ${index + 1}` : `Remove ${name}`
}

function defaultLimit(max: number) {
  return `Up to ${max} variables`
}

function VariablesForm({
  variables,
  onVariablesChange,
  onAdd,
  onSubmit,
  maxVariables = 50,
  pending = false,
  disabled = false,
  error,
  empty,
  nameLabel = "Name",
  valueLabel = "Value",
  addLabel = "Add variable",
  saveLabel = "Save",
  limitLabel = defaultLimit,
  removeLabel = defaultRemove,
  problemLabel = defaultProblem,
  className,
  ...props
}: VariablesFormProps) {
  const base = useId()
  const limitId = `${base}-limit`
  const problems = variableProblems(variables)
  const full = variables.length >= maxVariables
  const locked = disabled || pending
  const hasError = error !== undefined && error !== null && error !== false && error !== ""

  const update = (id: string, patch: Partial<VariableEntry>) =>
    onVariablesChange(variables.map((entry) => (entry.id === id ? { ...entry, ...patch } : entry)))

  return (
    <form
      data-slot="variables-form"
      aria-busy={pending || undefined}
      className={cn("grid min-w-0 gap-3", className)}
      onSubmit={(event) => {
        event.preventDefault()
        if (!locked && problems.size === 0) onSubmit?.(variables)
      }}
      {...props}
    >
      {variables.length === 0 ? (
        empty && <div className="min-w-0 rounded-lg bg-surface-2 p-3 text-sm text-muted-foreground">{empty}</div>
      ) : (
        <ul data-slot="variables-form-rows" className="grid min-w-0 gap-2">
          {variables.map((entry, index) => {
            const found = problems.get(entry.id)
            const problem = found === "empty" && entry.value === "" ? undefined : found
            const errorId = `${base}-${index}-error`
            return (
              <li
                key={entry.id}
                data-slot="variables-form-row"
                data-invalid={problem ? true : undefined}
                className="grid min-w-0 grid-cols-[minmax(0,2fr)_minmax(0,3fr)_auto] items-start gap-2"
              >
                <Input
                  aria-label={`${nameLabel} ${index + 1}`}
                  value={entry.name}
                  disabled={locked}
                  spellCheck={false}
                  autoComplete="off"
                  maxLength={maxVariableName}
                  className="font-mono"
                  aria-invalid={problem ? true : undefined}
                  aria-describedby={problem ? errorId : undefined}
                  onChange={(event) => update(entry.id, { name: event.currentTarget.value })}
                />
                <Input
                  aria-label={`${valueLabel} ${index + 1}`}
                  value={entry.value}
                  disabled={locked}
                  type={entry.secret ? "password" : "text"}
                  spellCheck={false}
                  autoComplete="off"
                  maxLength={4096}
                  onChange={(event) => update(entry.id, { value: event.currentTarget.value })}
                />
                <IconButton
                  label={removeLabel(entry.name, index)}
                  disabled={locked}
                  onClick={() => onVariablesChange(variables.filter((item) => item.id !== entry.id))}
                >
                  <Trash2 aria-hidden />
                </IconButton>
                {problem && (
                  <p id={errorId} className="col-span-full min-w-0 text-xs text-danger [overflow-wrap:anywhere]">
                    {problemLabel(problem)}
                  </p>
                )}
              </li>
            )
          })}
        </ul>
      )}
      <div data-slot="variables-form-error" aria-live="polite" className="-mt-3 min-w-0 not-empty:mt-0">
        {hasError && <p className="min-w-0 text-sm text-danger [overflow-wrap:anywhere]">{error}</p>}
      </div>
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <Button size="sm" disabled={locked || full} aria-describedby={full ? limitId : undefined} onClick={onAdd}>
          <Plus aria-hidden />
          <span className="truncate">{addLabel}</span>
        </Button>
        {full && (
          <span id={limitId} className="min-w-0 text-xs text-muted-foreground tabular-nums">
            {limitLabel(maxVariables)}
          </span>
        )}
        {onSubmit && (
          <Button
            type="submit"
            size="sm"
            variant="primary"
            className="ms-auto"
            loading={pending}
            disabled={locked || problems.size > 0}
          >
            {saveLabel}
          </Button>
        )}
      </div>
    </form>
  )
}

export { VariablesForm }
