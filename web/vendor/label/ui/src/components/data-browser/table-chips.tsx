import { Table2 } from "lucide-react"
import { useState, type ComponentProps } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { formatCount } from "../data-display/table"
import { Chip } from "../tag"

export interface TableChip {
  name: string
  rowCount?: number
}

export interface TableChipsProps extends Omit<ComponentProps<"div">, "children" | "defaultValue" | "onChange"> {
  label: string
  tables: readonly TableChip[]
  value?: string
  defaultValue?: string
  onValueChange?: (name: string) => void
  limit?: number
  moreText?: (hidden: number) => string
  lessText?: string
}

const hardLimit = 1000

export interface TableChipsLabels {
  moreText: (hidden: number) => string
  lessText: string
}

export const tableChipsLabels: TableChipsLabels = {
  moreText: (hidden) => `+${hidden} more`,
  lessText: "Show less",
}

function TableChips({
  label,
  tables,
  value,
  defaultValue,
  onValueChange,
  limit = 40,
  moreText = tableChipsLabels.moreText,
  lessText = tableChipsLabels.lessText,
  className,
  ...props
}: TableChipsProps) {
  const [current, setCurrent] = useControllable(value, defaultValue ?? tables[0]?.name ?? "", onValueChange)
  const [expanded, setExpanded] = useState(false)
  const cap = Math.max(1, Math.min(hardLimit, Math.floor(Number.isFinite(limit) ? limit : 40)))
  const visible = expanded ? tables.slice(0, hardLimit) : tables.slice(0, cap)
  const hidden = tables.length - visible.length
  return (
    <div data-slot="table-chips" className={cn("flex min-w-0 flex-wrap items-center gap-1.5", className)} {...props}>
      <div role="group" aria-label={label} className="contents">
        {visible.map((table) => (
          <Chip
            key={table.name}
            data-slot="table-chip"
            pressed={table.name === current}
            title={table.name}
            count={table.rowCount === undefined ? undefined : formatCount(table.rowCount)}
            onClick={() => {
              if (table.name !== current) setCurrent(table.name)
            }}
          >
            <Table2 aria-hidden />
            <span className="min-w-0 truncate" dir="auto">
              {table.name}
            </span>
          </Chip>
        ))}
      </div>
      {(hidden > 0 || expanded) && tables.length > cap && (
        <button
          type="button"
          data-slot="table-chips-more"
          aria-expanded={expanded}
          onClick={() => setExpanded(!expanded)}
          className="inline-flex min-h-6 items-center rounded-full px-2.25 text-xs text-muted-foreground tabular-nums not-disabled:hover:bg-hover"
        >
          {expanded ? lessText : moreText(hidden)}
        </button>
      )}
    </div>
  )
}

export { TableChips }
