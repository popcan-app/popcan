import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"

export interface ReceiptSheetLine {
  id: string
  title: string
  note?: string
  amount: string
  saved?: string
}

export interface ReceiptSheetProps extends Omit<ComponentProps<"section">, "children" | "title"> {
  title: string
  date?: string
  lines: readonly ReceiptSheetLine[]
  total: string
  saved?: string
  extra?: readonly { id: string; label: string; value: string }[]
  busy?: boolean
  more?: ReactNode
  totalLabel?: string
  savedLabel?: string
}

export interface ReceiptSheetLabels {
  totalLabel: string
  savedLabel: string
}

export const receiptSheetLabels: ReceiptSheetLabels = { totalLabel: "Total", savedLabel: "You saved" }

const pair = "flex min-w-0 items-baseline justify-between gap-3.5"

function ReceiptSheet({
  title,
  date,
  lines,
  total,
  saved,
  extra,
  busy = false,
  more,
  totalLabel = receiptSheetLabels.totalLabel,
  savedLabel = receiptSheetLabels.savedLabel,
  className,
  ...props
}: ReceiptSheetProps) {
  return (
    <section
      data-slot="receipt-sheet"
      data-look="milk"
      aria-label={title}
      aria-busy={busy || undefined}
      className={cn("min-w-0 rounded-xl bg-paper px-4.5 pt-4.5 pb-4 text-sm text-paper-foreground", className)}
      {...props}
    >
      <div className="grid min-w-0 border-b border-border pb-3">
        <b dir="auto" className="text-base font-semibold [overflow-wrap:anywhere]">
          {title}
        </b>
        {date && <span className="text-xs text-muted-foreground">{date}</span>}
      </div>
      {lines.length > 0 && (
        <ul className="min-w-0 py-1.5">
          {lines.map((l) => (
            <li key={l.id} className="flex min-w-0 justify-between gap-3.5 py-1.5">
              <span className="grid min-w-0 content-start">
                <span dir="auto" className="font-medium [overflow-wrap:anywhere]">
                  {l.title}
                </span>
                {l.note && (
                  <span dir="auto" className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
                    {l.note}
                  </span>
                )}
              </span>
              <span className="grid max-w-1/2 shrink-0 content-start justify-items-end text-end tabular-nums">
                <b className="font-semibold">{l.amount}</b>
                {l.saved && <span className="text-xs text-ok">{l.saved}</span>}
              </span>
            </li>
          ))}
        </ul>
      )}
      {more}
      <dl className="grid min-w-0 gap-1 border-t border-border pt-2.75">
        <div className={pair}>
          <dt>{totalLabel}</dt>
          <dd className="text-xl font-semibold tabular-nums">{total}</dd>
        </div>
        {saved && (
          <div className={cn(pair, "text-ok")}>
            <dt>{savedLabel}</dt>
            <dd className="font-semibold tabular-nums">{saved}</dd>
          </div>
        )}
        {extra?.map((e) => (
          <div key={e.id} className={cn(pair, "text-muted-foreground")}>
            <dt dir="auto" className="min-w-0 [overflow-wrap:anywhere]">
              {e.label}
            </dt>
            <dd dir="auto" className="min-w-0 text-end font-semibold tabular-nums [overflow-wrap:anywhere]">
              {e.value}
            </dd>
          </div>
        ))}
      </dl>
    </section>
  )
}

export { ReceiptSheet }
