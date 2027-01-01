import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"

export interface PurchaseRowData {
  day?: string
  weekday?: string
  title: string
  note?: string
  amount: string
  saved?: string
}

export interface PurchaseRowProps extends Omit<ComponentProps<"button">, "children" | "onClick"> {
  purchase: PurchaseRowData
  selected?: boolean
  onOpen?: () => void
}

function PurchaseRow({ purchase: p, selected = false, onOpen, className, ...props }: PurchaseRowProps) {
  const dated = Boolean(p.day)
  const box = cn(
    "grid min-h-13.5 w-full min-w-0 items-center gap-3.5 py-2 text-start text-sm",
    dated
      ? "grid-cols-[3.75rem_minmax(0,1fr)_auto] max-md:grid-cols-[3.25rem_minmax(0,1fr)_auto]"
      : "grid-cols-[minmax(0,1fr)_auto]",
    className,
  )
  const inner = (
    <>
      {dated && (
        <span className="grid min-w-0">
          <span className="font-medium">{p.day}</span>
          {p.weekday && <span className="text-xs text-muted-foreground">{p.weekday}</span>}
        </span>
      )}
      <span className="grid min-w-0">
        <span dir="auto" title={p.title} className="truncate font-semibold">
          {p.title}
        </span>
        {p.note && (
          <span dir="auto" title={p.note} className="truncate text-xs text-muted-foreground">
            {p.note}
          </span>
        )}
      </span>
      <span className="grid max-w-40 min-w-0 justify-items-end text-end tabular-nums">
        <b dir="auto" className="font-semibold [overflow-wrap:anywhere]">
          {p.amount}
        </b>
        {p.saved && <span className="text-xs text-ok [overflow-wrap:anywhere]">{p.saved}</span>}
      </span>
    </>
  )
  if (!onOpen)
    return (
      <div data-slot="purchase-row" className={box}>
        {inner}
      </div>
    )
  return (
    <button
      type="button"
      data-slot="purchase-row"
      aria-current={selected || undefined}
      onClick={onOpen}
      className={cn(
        box,
        "-mx-2 w-[calc(100%+1rem)] rounded-lg px-2 outline-hidden hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring aria-[current]:bg-selected",
      )}
      {...props}
    >
      {inner}
    </button>
  )
}

export { PurchaseRow }
