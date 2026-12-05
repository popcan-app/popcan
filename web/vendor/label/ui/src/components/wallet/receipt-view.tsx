import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { KpiTile } from "../backups/kpi-tile"
import { AppIcon } from "../launcher/app-icon"
import type { AppColor } from "../launcher/tint"
import { Meter } from "../meter"
import { WidgetCode } from "../widgets/widget-code"
import { WalletDetailFooter } from "./wallet-detail"

export const maxReceiptLines = 100

export interface ReceiptLine {
  id: string
  name: string
  price: string
}

export interface ReceiptViewProps extends Omit<ComponentProps<"div">, "children" | "color"> {
  store: string
  appName?: string
  color?: AppColor
  date: string
  number: string
  lines: readonly ReceiptLine[]
  total: string
  bars?: readonly number[]
  returnWindow?: { daysLeft: number; days: number }
  warranty?: { value: string; until: string }
  actions?: ReactNode
  source?: ReactNode
  totalLabel?: string
  barcodeLabel?: string
  returnLabel?: string
  returnLeftText?: (days: number) => string
  returnOfText?: (days: number) => string
  returnMeterLabel?: string
  warrantyLabel?: string
  moreLinesText?: (count: number) => string
}

export interface ReceiptViewLabels {
  totalLabel: string
  barcodeLabel: string
  returnLabel: string
  returnLeftText: (days: number) => string
  returnOfText: (days: number) => string
  returnMeterLabel: string
  warrantyLabel: string
  moreLinesText: (count: number) => string
}

export const receiptViewLabels: ReceiptViewLabels = {
  totalLabel: "Total",
  barcodeLabel: "Receipt barcode",
  returnLabel: "Return window",
  returnLeftText: (days) => `${days} ${days === 1 ? "day" : "days"} left`,
  returnOfText: (days) => `of ${days} days`,
  returnMeterLabel: "Return window left",
  warrantyLabel: "Warranty",
  moreLinesText: (count) => `+${count} more`,
}

export const returnWarnDays = 10

function ReceiptView({
  store,
  appName,
  color,
  date,
  number,
  lines,
  total,
  bars,
  returnWindow,
  warranty,
  actions,
  source,
  totalLabel = receiptViewLabels.totalLabel,
  barcodeLabel = receiptViewLabels.barcodeLabel,
  returnLabel = receiptViewLabels.returnLabel,
  returnLeftText = receiptViewLabels.returnLeftText,
  returnOfText = receiptViewLabels.returnOfText,
  returnMeterLabel = receiptViewLabels.returnMeterLabel,
  warrantyLabel = receiptViewLabels.warrantyLabel,
  moreLinesText = receiptViewLabels.moreLinesText,
  className,
  ...props
}: ReceiptViewProps) {
  const shown = lines.slice(0, maxReceiptLines)
  const hidden = lines.length - shown.length
  const returnTone = returnWindow && returnWindow.daysLeft < returnWarnDays ? "warn" : "ok"
  return (
    <div
      data-slot="receipt-view"
      className={cn(
        "grid min-w-0 content-start gap-4 md:grid-cols-[minmax(0,20rem)_minmax(0,1fr)] md:items-start",
        className,
      )}
      {...props}
    >
      <div className="grid min-w-0">
        <div className="grid min-w-0 gap-2.5 bg-paper px-4.5 pt-4.5 pb-4 text-paper-foreground">
          <div className="flex min-w-0 items-center justify-center gap-2 text-sm">
            {color && <AppIcon name={appName ?? store} color={color} size="sm" />}
            <span className="min-w-0 truncate font-bold" title={store} dir="auto">
              {store}
            </span>
          </div>
          <div className="flex min-w-0 justify-between gap-2 border-b border-dashed border-paper-foreground/20 pb-2 font-mono text-2xs text-paper-foreground/70">
            <span className="shrink-0">{date}</span>
            <span className="min-w-0 truncate" dir="ltr" title={number}>
              #{number}
            </span>
          </div>
          <ul className="grid min-w-0 gap-1 font-mono text-xs">
            {shown.map((line) => (
              <li key={line.id} className="flex min-w-0 justify-between gap-2.5">
                <span className="min-w-0 truncate" title={line.name} dir="auto">
                  {line.name}
                </span>
                <span className="shrink-0 tabular-nums">{line.price}</span>
              </li>
            ))}
            {hidden > 0 && <li className="text-paper-foreground/70 tabular-nums">{moreLinesText(hidden)}</li>}
          </ul>
          <div className="flex min-w-0 justify-between gap-3 border-t border-dashed border-paper-foreground/20 pt-2 font-mono text-base font-medium">
            <span className="min-w-0 truncate uppercase">{totalLabel}</span>
            <span className="shrink-0 tabular-nums">{total}</span>
          </div>
          {bars && bars.length > 0 && (
            <WidgetCode kind="barcode" bars={bars} label={barcodeLabel} className="bg-transparent p-0 [&_svg]:h-9" />
          )}
        </div>
        <span
          aria-hidden
          className="block h-2 bg-[conic-gradient(from_135deg_at_50%_0,var(--color-paper)_90deg,transparent_0)] bg-[length:0.875rem_0.5rem] bg-repeat-x"
        />
      </div>
      <div className="grid min-w-0 content-start gap-3">
        {returnWindow && (
          <KpiTile
            label={returnLabel}
            value={returnLeftText(returnWindow.daysLeft)}
            hint={returnOfText(returnWindow.days)}
            tone={returnTone}
          >
            <Meter
              value={returnWindow.daysLeft}
              max={returnWindow.days}
              label={returnMeterLabel}
              tone={returnTone}
              className="mt-1"
            />
          </KpiTile>
        )}
        {warranty && <KpiTile label={warrantyLabel} value={warranty.value} hint={warranty.until} tone="neutral" />}
        <WalletDetailFooter actions={actions} source={source} />
      </div>
    </div>
  )
}

export { ReceiptView }
