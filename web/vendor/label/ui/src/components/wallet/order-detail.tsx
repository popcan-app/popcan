import { useMemo, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { KpiTile } from "../backups/kpi-tile"
import { Button } from "../button"
import { DataTable, type DataTableColumn } from "../data-display/data-table"
import { AppIcon } from "../launcher/app-icon"
import type { AppColor } from "../launcher/tint"
import { Meter } from "../meter"
import { SectionHeading } from "../section-heading"
import type { ModuleMatrix } from "../widgets/code-matrix"
import { WidgetCode } from "../widgets/widget-code"
import { StepTrack, type StepTrackStep } from "../step-track"
import { WalletDetailFooter, WalletDetailHeader } from "./wallet-detail"

export const maxOrderItems = 200

export interface OrderItem {
  id: string
  name: string
  qty: string
  price: string
}

export interface OrderLocker {
  number: string
  modules: ModuleMatrix
  slug?: string
  code?: string
  daysLeft: number
  days: number
}

export interface OrderDetailProps extends Omit<ComponentProps<"div">, "children" | "title" | "color"> {
  title: string
  subtitle?: string
  storeName?: string
  color?: AppColor
  steps: readonly StepTrackStep[]
  current: number
  delivered?: boolean
  eta: string
  etaHint?: string
  locker?: OrderLocker
  onRevealCode?: () => void
  items: readonly OrderItem[]
  total: string
  actions?: ReactNode
  source?: ReactNode
  stepsLabel?: string
  arrivesLabel?: string
  waitingLabel?: string
  lockerTitle?: (number: string) => string
  lockerCodeLabel?: (number: string) => string
  lockerHint?: string
  codeHiddenLabel?: string
  revealLabel?: string
  codeKeptText?: string
  windowLabel?: string
  daysLeftText?: (days: number) => string
  itemsTitle?: string
  itemHeader?: string
  qtyHeader?: string
  priceHeader?: string
}

export interface OrderDetailLabels {
  stepsLabel: string
  arrivesLabel: string
  waitingLabel: string
  lockerTitle: (number: string) => string
  lockerCodeLabel: (number: string) => string
  lockerHint: string
  codeHiddenLabel: string
  revealLabel: string
  codeKeptText: string
  windowLabel: string
  daysLeftText: (days: number) => string
  itemsTitle: string
  itemHeader: string
  qtyHeader: string
  priceHeader: string
}

export const orderDetailLabels: OrderDetailLabels = {
  stepsLabel: "Delivery progress",
  arrivesLabel: "Arrives",
  waitingLabel: "Waiting for you",
  lockerTitle: (number) => `Locker ${number}`,
  lockerCodeLabel: (number) => `Locker ${number} code`,
  lockerHint: "Show this at the locker, or enter the code.",
  codeHiddenLabel: "Code hidden",
  revealLabel: "Reveal",
  codeKeptText: "Code kept in Passwords as",
  windowLabel: "Pick-up window used",
  daysLeftText: (days) => `${days} ${days === 1 ? "day" : "days"} left, then it goes back`,
  itemsTitle: "Items",
  itemHeader: "Item",
  qtyHeader: "Qty",
  priceHeader: "Price",
}

const nameCell = (row: OrderItem) => <span className="block truncate">{row.name}</span>
const qtyCell = (row: OrderItem) => <span className="text-muted-foreground tabular-nums">{row.qty}</span>
const priceCell = (row: OrderItem) => <span className="tabular-nums">{row.price}</span>
const itemId = (row: OrderItem) => row.id

function itemColumns(item: string, qty: string, price: string): DataTableColumn<OrderItem>[] {
  return [
    { id: "name", header: item, cell: nameCell },
    { id: "qty", header: qty, cell: qtyCell },
    { id: "price", header: price, align: "end", cell: priceCell },
  ]
}

function OrderDetail({
  title,
  subtitle,
  storeName,
  color,
  steps,
  current,
  delivered = false,
  eta,
  etaHint,
  locker,
  onRevealCode,
  items,
  total,
  actions,
  source,
  stepsLabel = orderDetailLabels.stepsLabel,
  arrivesLabel = orderDetailLabels.arrivesLabel,
  waitingLabel = orderDetailLabels.waitingLabel,
  lockerTitle = orderDetailLabels.lockerTitle,
  lockerCodeLabel = orderDetailLabels.lockerCodeLabel,
  lockerHint = orderDetailLabels.lockerHint,
  codeHiddenLabel = orderDetailLabels.codeHiddenLabel,
  revealLabel = orderDetailLabels.revealLabel,
  codeKeptText = orderDetailLabels.codeKeptText,
  windowLabel = orderDetailLabels.windowLabel,
  daysLeftText = orderDetailLabels.daysLeftText,
  itemsTitle = orderDetailLabels.itemsTitle,
  itemHeader = orderDetailLabels.itemHeader,
  qtyHeader = orderDetailLabels.qtyHeader,
  priceHeader = orderDetailLabels.priceHeader,
  className,
  ...props
}: OrderDetailProps) {
  const columns = useMemo(() => itemColumns(itemHeader, qtyHeader, priceHeader), [itemHeader, qtyHeader, priceHeader])
  const icon = useMemo(
    () => (color ? <AppIcon name={storeName ?? title} color={color} size="lg" /> : undefined),
    [color, storeName, title],
  )
  const totalNode = useMemo(() => <span className="text-sm tabular-nums">{total}</span>, [total])
  return (
    <div data-slot="order-detail" className={cn("grid min-w-0 content-start gap-4", className)} {...props}>
      <WalletDetailHeader icon={icon} title={title} subtitle={subtitle} />
      <StepTrack steps={steps} current={current} complete={delivered} label={stepsLabel} />
      <KpiTile label={locker ? waitingLabel : arrivesLabel} value={eta} hint={etaHint} tone="neutral" />
      {locker && (
        <div
          data-slot="order-detail-locker"
          className="flex min-w-0 flex-wrap items-start gap-4 rounded-xl bg-card p-3.5 text-card-foreground shadow-card"
        >
          <WidgetCode
            kind="qr"
            modules={locker.modules}
            label={lockerCodeLabel(locker.number)}
            className="w-28 flex-none"
          />
          <div className="grid min-w-0 flex-1 gap-1.5">
            <span className="font-semibold">{lockerTitle(locker.number)}</span>
            <span className="text-sm text-muted-foreground">{lockerHint}</span>
            <span className="flex min-w-0 flex-wrap items-center gap-2">
              {locker.code ? (
                <code className="min-w-0 font-mono tracking-wider [overflow-wrap:anywhere]" dir="ltr">
                  {locker.code}
                </code>
              ) : (
                <>
                  <span className="font-mono">
                    <span aria-hidden>•••• ••</span>
                    <span className="sr-only">{codeHiddenLabel}</span>
                  </span>
                  {onRevealCode && (
                    <Button size="sm" variant="ghost" onClick={onRevealCode}>
                      {revealLabel}
                    </Button>
                  )}
                </>
              )}
            </span>
            {locker.slug && (
              <span className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
                {codeKeptText}{" "}
                <code className="font-mono" dir="ltr">
                  {locker.slug}
                </code>
              </span>
            )}
            <Meter
              value={Math.max(0, locker.days - locker.daysLeft)}
              max={locker.days}
              label={windowLabel}
              tone="warn"
            />
            <span className="text-xs text-warn">{daysLeftText(locker.daysLeft)}</span>
          </div>
        </div>
      )}
      <SectionHeading title={itemsTitle} as="h3" variant="title" className="px-0" action={totalNode} />
      <DataTable
        label={itemsTitle}
        layout="table"
        rows={items.slice(0, maxOrderItems)}
        getRowId={itemId}
        columns={columns}
      />
      <WalletDetailFooter actions={actions} source={source} />
    </div>
  )
}

export { OrderDetail }
