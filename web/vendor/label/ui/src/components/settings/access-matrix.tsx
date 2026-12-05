import type { ComponentProps, CSSProperties, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { LevelSelect, levelSelectLabels, type LevelOption } from "./level-select"

export interface AccessCapability<Level extends string = string> {
  id: string
  label: string
  levels: readonly LevelOption<Level>[]
}

export interface AccessRow<Level extends string = string> {
  id: string
  name: string
  description?: string
  icon?: ReactNode
  levels: Readonly<Partial<Record<string, Level>>>
  disabled?: boolean
}

export interface AccessMatrixLabels {
  who: string
  empty: string
  cellLabel: (row: string, description: string | undefined, capability: string) => string
  moreRows: (count: number) => string
  placeholder: string
}

export const accessMatrixLabels: AccessMatrixLabels = {
  who: "Who",
  empty: "No one to set access for",
  cellLabel: (row, description, capability) =>
    description ? `${row} · ${description} · ${capability}` : `${row} · ${capability}`,
  moreRows: (count) => (count === 1 ? "1 more not shown" : `${count} more not shown`),
  placeholder: levelSelectLabels.placeholder,
}

export interface AccessMatrixProps<Level extends string = string> extends Omit<ComponentProps<"div">, "children"> {
  label: string
  capabilities: readonly AccessCapability<Level>[]
  rows: readonly AccessRow<Level>[]
  onLevelChange: (rowId: string, capabilityId: string, level: Level) => void
  disabled?: boolean
  maxRows?: number
  empty?: ReactNode
  labels?: Partial<AccessMatrixLabels>
}

const maxCapabilities = 8

function AccessMatrix<Level extends string = string>({
  label,
  capabilities,
  rows,
  onLevelChange,
  disabled = false,
  maxRows = 200,
  empty,
  labels,
  className,
  style,
  ...props
}: AccessMatrixProps<Level>) {
  const text = { ...accessMatrixLabels, ...labels }
  const columns = capabilities.slice(0, maxCapabilities)
  const cap = Number.isFinite(maxRows) ? Math.max(0, Math.floor(maxRows)) : 200
  const shown = rows.slice(0, cap)
  const hidden = rows.length - shown.length
  const template = {
    "--access-columns": `minmax(11rem,1fr) repeat(${columns.length}, minmax(7.25rem,8.75rem))`,
  } as CSSProperties
  const row = "grid min-w-0 grid-cols-(--access-columns) items-center gap-2 px-3 py-1.5"
  return (
    <div
      data-slot="access-matrix"
      className={cn("grid min-w-0 gap-1.5", className)}
      style={{ ...template, ...style }}
      {...props}
    >
      <div
        role="table"
        aria-label={label}
        aria-rowcount={Math.max(rows.length, 1) + 1}
        className="grid min-w-0 divide-y divide-border overflow-x-auto rounded-lg border border-border bg-surface"
      >
        <div role="rowgroup" className="grid min-w-0">
          <div role="row" aria-rowindex={1} className={cn(row, "min-h-8 text-2xs font-semibold text-muted-foreground")}>
            <span role="columnheader" className="min-w-0 truncate" title={text.who}>
              {text.who}
            </span>
            {columns.map((capability) => (
              <span
                key={capability.id}
                role="columnheader"
                dir="auto"
                className="min-w-0 truncate"
                title={capability.label}
              >
                {capability.label}
              </span>
            ))}
          </div>
        </div>
        <div role="rowgroup" className="grid min-w-0 divide-y divide-border">
          {shown.length === 0 ? (
            <div role="row" aria-rowindex={2} className="grid min-w-0">
              <div
                role="cell"
                aria-colspan={columns.length + 1}
                className="min-w-0 px-3 py-4 text-sm text-muted-foreground [overflow-wrap:anywhere]"
              >
                {empty ?? text.empty}
              </div>
            </div>
          ) : (
            shown.map((entry, index) => (
              <div
                key={entry.id}
                role="row"
                aria-rowindex={index + 2}
                data-slot="access-matrix-row"
                className={cn(row, "min-h-12.5")}
              >
                <div role="rowheader" className="flex min-w-0 items-center gap-2.5">
                  {entry.icon && (
                    <span aria-hidden className="shrink-0">
                      {entry.icon}
                    </span>
                  )}
                  <span className="grid min-w-0 leading-snug">
                    <span className="min-w-0 truncate text-sm font-medium" dir="auto" title={entry.name}>
                      {entry.name}
                    </span>
                    {entry.description && (
                      <span
                        className="min-w-0 truncate text-2xs text-muted-foreground"
                        dir="auto"
                        title={entry.description}
                      >
                        {entry.description}
                      </span>
                    )}
                  </span>
                </div>
                {columns.map((capability) => (
                  <div key={capability.id} role="cell" className="min-w-0">
                    <LevelSelect<Level>
                      label={text.cellLabel(entry.name, entry.description, capability.label)}
                      value={entry.levels[capability.id]}
                      options={capability.levels}
                      placeholder={text.placeholder}
                      disabled={disabled || entry.disabled}
                      onValueChange={(level) => onLevelChange(entry.id, capability.id, level)}
                      className="w-full max-w-35"
                    />
                  </div>
                ))}
              </div>
            ))
          )}
        </div>
      </div>
      {hidden > 0 && (
        <p data-slot="access-matrix-more" className="min-w-0 px-1 text-xs text-muted-foreground tabular-nums">
          {text.moreRows(hidden)}
        </p>
      )}
    </div>
  )
}

export { AccessMatrix }
