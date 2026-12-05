import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import type { AppColor } from "../launcher/tint"
import type { ModuleMatrix } from "../widgets/code-matrix"
import { WidgetCode } from "../widgets/widget-code"
import { appFill, appInkClass } from "./app-fill"
import { WalletDetailFooter } from "./wallet-detail"

export const maxTicketFields = 3

const noFields: readonly TicketField[] = []

export interface TicketField {
  label: string
  value: string
}

export interface TicketNotchProps extends Omit<ComponentProps<"span">, "children"> {
  side: "start" | "end"
}

function TicketNotch({ side, className, ...props }: TicketNotchProps) {
  return (
    <span
      data-slot="ticket-notch"
      data-side={side}
      aria-hidden
      className={cn(
        "absolute size-4.5 -translate-y-1/2 rounded-full bg-background",
        side === "start" ? "-start-2.25" : "-end-2.25",
        className,
      )}
      {...props}
    />
  )
}

export interface TicketViewProps extends Omit<ComponentProps<"div">, "children" | "title" | "color"> {
  appName: string
  color: AppColor
  icon?: ReactNode
  date: string
  headline: string
  title: string
  subtitle?: string
  time: string
  fields?: readonly TicketField[]
  modules: ModuleMatrix
  actions?: ReactNode
  source?: ReactNode
  timeLabel?: string
  codeLabel?: string
  scanHint?: string
}

export interface TicketViewLabels {
  timeLabel: string
  codeLabel: string
  scanHint: string
}

export const ticketViewLabels: TicketViewLabels = {
  timeLabel: "Time",
  codeLabel: "Entry code",
  scanHint: "Scan at the entrance",
}

function TicketView({
  appName,
  color,
  icon,
  date,
  headline,
  title,
  subtitle,
  time,
  fields = noFields,
  modules,
  actions,
  source,
  timeLabel = ticketViewLabels.timeLabel,
  codeLabel = ticketViewLabels.codeLabel,
  scanHint = ticketViewLabels.scanHint,
  className,
  ...props
}: TicketViewProps) {
  const rows = [{ label: timeLabel, value: time }, ...fields.slice(0, maxTicketFields)]
  return (
    <div data-slot="ticket-view" className={cn("grid min-w-0 content-start gap-4", className)} {...props}>
      <article className="mx-auto grid w-full max-w-105 min-w-0 rounded-3xl shadow-pass">
        <div
          className={cn(
            "grid min-w-0 gap-1.5 rounded-t-3xl bg-linear-160 from-paper/10 to-stage/20 px-4.5 py-4",
            appFill[color],
            appInkClass(color),
          )}
        >
          <div className="flex min-w-0 items-center gap-1.5 text-xs opacity-90 [&_svg]:size-4 [&_svg]:shrink-0">
            {icon && (
              <span aria-hidden className="flex shrink-0">
                {icon}
              </span>
            )}
            <span className="min-w-0 truncate" title={appName} dir="auto">
              {appName}
            </span>
            <span className="ms-auto shrink-0 tabular-nums">{date}</span>
          </div>
          <span
            className="mt-1.5 text-3xl leading-tight font-semibold tracking-tight tabular-nums [overflow-wrap:anywhere]"
            dir="auto"
          >
            {headline}
          </span>
          <span className="text-body opacity-90 [overflow-wrap:anywhere]" dir="auto">
            {subtitle ? `${title} · ${subtitle}` : title}
          </span>
          <dl className="mt-2.5 grid min-w-0 grid-cols-4 gap-2">
            {rows.map((row) => (
              <div key={row.label} className="grid min-w-0">
                <dt className="truncate text-2xs tracking-wide uppercase opacity-75" title={row.label}>
                  {row.label}
                </dt>
                <dd className="truncate text-title font-semibold tabular-nums" title={row.value} dir="auto">
                  {row.value}
                </dd>
              </div>
            ))}
          </dl>
        </div>
        <div aria-hidden className="relative h-4.5 bg-surface">
          <TicketNotch side="start" className="top-1/2" />
          <TicketNotch side="end" className="top-1/2" />
          <span className="absolute inset-x-3.5 top-1/2 border-t-2 border-dashed border-border" />
        </div>
        <div className="grid min-w-0 justify-items-center gap-1.5 rounded-b-3xl bg-surface px-4.5 pt-2 pb-4.5">
          <WidgetCode kind="qr" modules={modules} label={codeLabel} className="size-27.5 flex-none rounded-xl" />
          <span className="text-label text-muted-foreground">{scanHint}</span>
        </div>
      </article>
      <WalletDetailFooter actions={actions} source={source} />
    </div>
  )
}

export { TicketNotch, TicketView }
