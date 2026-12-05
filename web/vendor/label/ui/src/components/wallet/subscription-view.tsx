import { Clock, TriangleAlert } from "lucide-react"
import { useMemo, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { KpiTile } from "../backups/kpi-tile"
import { Button } from "../button"
import { Callout } from "../callout"
import { DataTable, type DataTableColumn } from "../data-display/data-table"
import { AppIcon } from "../launcher/app-icon"
import type { AppColor } from "../launcher/tint"
import { Meter } from "../meter"
import { SectionHeading } from "../section-heading"
import { WalletDetailFooter, WalletDetailHeader } from "./wallet-detail"

export const maxCharges = 200

export type SubscriptionPeriod = "month" | "year"

export interface SubscriptionCharge {
  id: string
  what: string
  date: string
  amount: string
}

export interface SubscriptionViewProps extends Omit<ComponentProps<"div">, "children" | "color"> {
  name: string
  appName?: string
  color?: AppColor
  usage?: string
  price: string
  period: SubscriptionPeriod
  nextCharge: string
  daysLeft: number
  yearTotal: string
  yearHint?: string
  charges: readonly SubscriptionCharge[]
  trial?: { endsOn: string; priceAfter: string }
  idle?: { days: number; spent: string }
  onCancelTrial?: () => void
  onKeepTrial?: () => void
  actions?: ReactNode
  source?: ReactNode
  priceLabel?: string
  periodText?: (period: SubscriptionPeriod) => string
  nextChargeLabel?: string
  inDaysText?: (days: number) => string
  periodMeterLabel?: string
  yearLabel?: string
  chargesTitle?: string
  whatHeader?: string
  dateHeader?: string
  amountHeader?: string
  noChargesText?: string
  trialTitle?: (endsOn: string) => string
  trialText?: (priceAfter: string) => string
  cancelTrialLabel?: string
  keepTrialLabel?: string
  idleTitle?: (days: number) => string
  idleText?: (spent: string) => string
}

export interface SubscriptionViewLabels {
  periodText: (period: SubscriptionPeriod) => string
  priceLabel: string
  nextChargeLabel: string
  inDaysText: (days: number) => string
  periodMeterLabel: string
  yearLabel: string
  chargesTitle: string
  whatHeader: string
  dateHeader: string
  amountHeader: string
  noChargesText: string
  trialTitle: (endsOn: string) => string
  trialText: (priceAfter: string) => string
  cancelTrialLabel: string
  keepTrialLabel: string
  idleTitle: (days: number) => string
  idleText: (spent: string) => string
}

export const subscriptionViewLabels: SubscriptionViewLabels = {
  periodText: (period) => `a ${period}`,
  priceLabel: "Price",
  nextChargeLabel: "Next charge",
  inDaysText: (days) => (days === 0 ? "today" : `in ${days} ${days === 1 ? "day" : "days"}`),
  periodMeterLabel: "Billing period passed",
  yearLabel: "This year",
  chargesTitle: "Charges",
  whatHeader: "What",
  dateHeader: "Date",
  amountHeader: "Amount",
  noChargesText: "No charges yet",
  trialTitle: (endsOn) => `Free trial ends ${endsOn}`,
  trialText: (priceAfter) =>
    `After that it costs ${priceAfter}. The agent can cancel it in the app; you approve the last step.`,
  cancelTrialLabel: "Cancel the trial",
  keepTrialLabel: "Keep it",
  idleTitle: (days) => `Not used for ${days} days`,
  idleText: (spent) => `That's ${spent} spent since you last opened it.`,
}

const cycleDays: Record<SubscriptionPeriod, number> = { month: 30, year: 365 }

export function periodPassed(daysLeft: number, period: SubscriptionPeriod): number {
  const cycle = cycleDays[period]
  if (!Number.isFinite(daysLeft)) return 0
  return cycle - Math.min(cycle, Math.max(0, Math.floor(daysLeft)))
}

const whatCell = (row: SubscriptionCharge) => <span className="block truncate">{row.what}</span>
const dateCell = (row: SubscriptionCharge) => <span className="text-muted-foreground tabular-nums">{row.date}</span>
const amountCell = (row: SubscriptionCharge) => <span className="tabular-nums">{row.amount}</span>
const chargeId = (row: SubscriptionCharge) => row.id

function chargeColumns(what: string, date: string, amount: string): DataTableColumn<SubscriptionCharge>[] {
  return [
    { id: "what", header: what, cell: whatCell },
    { id: "date", header: date, cell: dateCell },
    { id: "amount", header: amount, align: "end", cell: amountCell },
  ]
}

const alertIcon = <TriangleAlert aria-hidden />
const clockIcon = <Clock aria-hidden />

function SubscriptionView({
  name,
  appName,
  color,
  usage,
  price,
  period,
  nextCharge,
  daysLeft,
  yearTotal,
  yearHint,
  charges,
  trial,
  idle,
  onCancelTrial,
  onKeepTrial,
  actions,
  source,
  priceLabel = subscriptionViewLabels.priceLabel,
  periodText = subscriptionViewLabels.periodText,
  nextChargeLabel = subscriptionViewLabels.nextChargeLabel,
  inDaysText = subscriptionViewLabels.inDaysText,
  periodMeterLabel = subscriptionViewLabels.periodMeterLabel,
  yearLabel = subscriptionViewLabels.yearLabel,
  chargesTitle = subscriptionViewLabels.chargesTitle,
  whatHeader = subscriptionViewLabels.whatHeader,
  dateHeader = subscriptionViewLabels.dateHeader,
  amountHeader = subscriptionViewLabels.amountHeader,
  noChargesText = subscriptionViewLabels.noChargesText,
  trialTitle = subscriptionViewLabels.trialTitle,
  trialText = subscriptionViewLabels.trialText,
  cancelTrialLabel = subscriptionViewLabels.cancelTrialLabel,
  keepTrialLabel = subscriptionViewLabels.keepTrialLabel,
  idleTitle = subscriptionViewLabels.idleTitle,
  idleText = subscriptionViewLabels.idleText,
  className,
  ...props
}: SubscriptionViewProps) {
  const columns = useMemo(
    () => chargeColumns(whatHeader, dateHeader, amountHeader),
    [whatHeader, dateHeader, amountHeader],
  )
  const icon = useMemo(
    () => (color ? <AppIcon name={appName ?? name} color={color} size="lg" /> : undefined),
    [appName, color, name],
  )
  const cycle = cycleDays[period]
  return (
    <div data-slot="subscription-view" className={cn("grid min-w-0 content-start gap-4", className)} {...props}>
      <WalletDetailHeader icon={icon} title={name} subtitle={usage} />
      {trial && (
        <Callout
          tone="danger"
          icon={alertIcon}
          title={trialTitle(trial.endsOn)}
          actions={
            onCancelTrial || onKeepTrial ? (
              <>
                {onCancelTrial && (
                  <Button size="sm" variant="danger" onClick={onCancelTrial}>
                    {cancelTrialLabel}
                  </Button>
                )}
                {onKeepTrial && (
                  <Button size="sm" onClick={onKeepTrial}>
                    {keepTrialLabel}
                  </Button>
                )}
              </>
            ) : undefined
          }
        >
          {trialText(trial.priceAfter)}
        </Callout>
      )}
      {idle && (
        <Callout tone="neutral" icon={clockIcon} title={idleTitle(idle.days)}>
          {idleText(idle.spent)}
        </Callout>
      )}
      <div className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(min(11rem,100%),1fr))] gap-3">
        <KpiTile label={priceLabel} value={price} hint={periodText(period)} tone="neutral" />
        <KpiTile label={nextChargeLabel} value={nextCharge} hint={inDaysText(daysLeft)} tone="neutral">
          <Meter value={periodPassed(daysLeft, period)} max={cycle} label={periodMeterLabel} className="mt-1" />
        </KpiTile>
        <KpiTile label={yearLabel} value={yearTotal} hint={yearHint} tone="neutral" />
      </div>
      <SectionHeading title={chargesTitle} as="h3" variant="title" className="px-0" />
      <DataTable
        label={chargesTitle}
        layout="table"
        rows={charges.slice(0, maxCharges)}
        getRowId={chargeId}
        columns={columns}
        empty={noChargesText}
      />
      <WalletDetailFooter actions={actions} source={source} />
    </div>
  )
}

export { SubscriptionView }
