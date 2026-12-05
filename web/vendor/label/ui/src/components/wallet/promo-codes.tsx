import { Bot, Percent, Plus } from "lucide-react"
import { useMemo, type ComponentProps } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { CopyButton } from "../data-display/copy-button"
import { Empty } from "../empty"
import { IconTile } from "../icon-tile"
import { AppIcon } from "../launcher/app-icon"
import type { AppColor } from "../launcher/tint"
import { SegmentedControl, SegmentedControlItem } from "../segmented-control"
import { ActorTag } from "../vault/actor-tag"
import type { ActorKind } from "../vault/vault"
import { appFill } from "./app-fill"
import { TicketNotch } from "./ticket-view"
import { WalletDetailFooter, WalletDetailHeader } from "./wallet-detail"

export const maxPromoCodes = 200

export type PromoCodeState = "active" | "expiring" | "used"
export type PromoCodeFilter = "active" | "used" | "all"

export interface PromoCode {
  code: string
  what: string
  appName: string
  color: AppColor
  until: string
  daysLeft?: number
  state: PromoCodeState
  source: ActorKind
  found?: string
}

export function filterPromoCodes(codes: readonly PromoCode[], filter: PromoCodeFilter): PromoCode[] {
  const seen = new Set<string>()
  return codes.filter((code) => {
    if (seen.has(code.code)) return false
    seen.add(code.code)
    return filter === "all" || code.state === filter || (filter === "active" && code.state === "expiring")
  })
}

export interface PromoCodeFilterLabels {
  active: string
  used: string
  all: string
}

export interface PromoCodesPaneProps extends Omit<ComponentProps<"div">, "children" | "onSelect" | "onCopy"> {
  codes: readonly PromoCode[]
  selectedCode?: string
  onSelect: (code: string) => void
  onCopy: (code: string) => void
  onAdd?: () => void
  onCheckout?: (code: string) => void
  filter?: PromoCodeFilter
  defaultFilter?: PromoCodeFilter
  onFilterChange?: (filter: PromoCodeFilter) => void
  title?: string
  description?: string
  filterLabel?: string
  filterLabels?: PromoCodeFilterLabels
  listLabel?: string
  emptyTitle?: string
  emptyDescription?: string
  copyLabel?: (code: string) => string
  usedText?: string
  expiresTodayText?: string
  untilText?: (date: string) => string
  foundText?: (where: string) => string
  addLabel?: string
  checkoutLabel?: string
  checkoutHint?: string
}

export interface PromoCodesPaneLabels {
  title: string
  description: string
  filterLabel: string
  filterLabels: PromoCodeFilterLabels
  listLabel: string
  emptyTitle: string
  emptyDescription: string
  copyLabel: (code: string) => string
  usedText: string
  expiresTodayText: string
  untilText: (date: string) => string
  foundText: (where: string) => string
  addLabel: string
  checkoutLabel: string
  checkoutHint: string
}

export const promoCodesPaneLabels: PromoCodesPaneLabels = {
  title: "Promo codes",
  description: "Agents add codes they find in apps, emails and texts",
  filterLabel: "Codes",
  filterLabels: { active: "Active", used: "Used", all: "All" },
  listLabel: "Promo codes",
  emptyTitle: "No codes here",
  emptyDescription: "Agents add codes they find in apps, emails and texts.",
  copyLabel: (code) => `Copy ${code}`,
  usedText: "Used",
  expiresTodayText: "Expires today",
  untilText: (date) => `Until ${date}`,
  foundText: (where) => `Found ${where}`,
  addLabel: "Add a code",
  checkoutLabel: "Use at checkout",
  checkoutHint: "The agent enters the selected code in the app",
}

const filters: readonly PromoCodeFilter[] = ["active", "used", "all"]

function isFilter(value: string): value is PromoCodeFilter {
  return (filters as readonly string[]).includes(value)
}

const codesIcon = <IconTile icon={<Percent />} tone="agent" size="xl" />
const emptyIcon = <Percent />

function PromoCodesPane({
  codes,
  selectedCode,
  onSelect,
  onCopy,
  onAdd,
  onCheckout,
  filter: filterProp,
  defaultFilter = "active",
  onFilterChange,
  title = promoCodesPaneLabels.title,
  description = promoCodesPaneLabels.description,
  filterLabel = promoCodesPaneLabels.filterLabel,
  filterLabels = promoCodesPaneLabels.filterLabels,
  listLabel = promoCodesPaneLabels.listLabel,
  emptyTitle = promoCodesPaneLabels.emptyTitle,
  emptyDescription = promoCodesPaneLabels.emptyDescription,
  copyLabel = promoCodesPaneLabels.copyLabel,
  usedText = promoCodesPaneLabels.usedText,
  expiresTodayText = promoCodesPaneLabels.expiresTodayText,
  untilText = promoCodesPaneLabels.untilText,
  foundText = promoCodesPaneLabels.foundText,
  addLabel = promoCodesPaneLabels.addLabel,
  checkoutLabel = promoCodesPaneLabels.checkoutLabel,
  checkoutHint = promoCodesPaneLabels.checkoutHint,
  className,
  ...props
}: PromoCodesPaneProps) {
  const [filter, setFilter] = useControllable(filterProp, defaultFilter, onFilterChange)
  const list = filterPromoCodes(codes, filter).slice(0, maxPromoCodes)
  const current = codes.find((code) => code.code === selectedCode)
  const filterControl = useMemo(
    () => (
      <SegmentedControl
        aria-label={filterLabel}
        value={filter}
        onValueChange={(value) => {
          if (isFilter(value)) setFilter(value)
        }}
      >
        {filters.map((item) => (
          <SegmentedControlItem key={item} value={item}>
            {filterLabels[item]}
          </SegmentedControlItem>
        ))}
      </SegmentedControl>
    ),
    [filter, filterLabel, filterLabels, setFilter],
  )
  const canCheckout = current !== undefined && current.state !== "used" && list.includes(current)
  return (
    <div data-slot="promo-codes-pane" className={cn("grid min-w-0 content-start gap-4", className)} {...props}>
      <WalletDetailHeader icon={codesIcon} title={title} subtitle={description} end={filterControl} />
      {list.length === 0 ? (
        <Empty icon={emptyIcon} title={emptyTitle} description={emptyDescription} />
      ) : (
        <ul
          aria-label={listLabel}
          className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(min(15.625rem,100%),1fr))] gap-3"
        >
          {list.map((code) => {
            const selected = code.code === selectedCode
            const status =
              code.state === "used" ? usedText : code.daysLeft === 0 ? expiresTodayText : untilText(code.until)
            return (
              <li
                key={code.code}
                data-slot="promo-code"
                data-state={code.state}
                data-selected={selected || undefined}
                className={cn(
                  "relative grid min-w-0 gap-2 overflow-hidden rounded-xl bg-surface p-3 shadow-indicator data-selected:inset-ring-2 data-selected:inset-ring-primary",
                  code.state === "used" && "bg-surface-2",
                )}
              >
                <span aria-hidden className={cn("absolute inset-y-0 start-0 w-1", appFill[code.color])} />
                <TicketNotch side="start" className="top-[58%]" />
                <TicketNotch side="end" className="top-[58%]" />
                <button
                  type="button"
                  aria-current={selected || undefined}
                  onClick={() => onSelect(code.code)}
                  className="flex min-w-0 items-center gap-2.5 rounded-lg text-start"
                >
                  <AppIcon name={code.appName} color={code.color} size="sm" />
                  <span className="grid min-w-0 flex-1 leading-snug">
                    <span
                      className={cn("truncate text-sm font-bold", code.state === "used" && "text-muted-foreground")}
                      dir="auto"
                      title={code.what}
                    >
                      {code.what}
                    </span>
                    <span className="truncate text-xs text-muted-foreground" dir="auto" title={code.appName}>
                      {code.appName}
                    </span>
                  </span>
                </button>
                <div
                  className={cn(
                    "flex min-w-0 items-center gap-1.5 rounded-lg border-[1.5px] border-dashed bg-background px-2.5 py-1.5",
                    code.state === "expiring" ? "border-warn/50" : "border-border",
                  )}
                >
                  <code
                    className={cn(
                      "min-w-0 flex-1 truncate font-mono text-title font-medium tracking-wider",
                      code.state === "used" && "text-muted-foreground line-through",
                    )}
                    dir="ltr"
                    title={code.code}
                  >
                    {code.code}
                  </code>
                  <CopyButton copyLabel={copyLabel(code.code)} onClick={() => onCopy(code.code)} />
                </div>
                <div className="flex min-w-0 flex-wrap items-center gap-1.5 text-2xs">
                  <span
                    className={cn(
                      "min-w-0 tabular-nums",
                      code.state === "expiring" ? "text-warn" : "text-muted-foreground",
                    )}
                  >
                    {status}
                  </span>
                  <ActorTag actor={code.source} size="sm" className="ms-auto" />
                </div>
                {code.found && (
                  <p className="min-w-0 text-2xs text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
                    {foundText(code.found)}
                  </p>
                )}
              </li>
            )
          })}
        </ul>
      )}
      <WalletDetailFooter
        actions={
          onAdd || onCheckout ? (
            <>
              {onAdd && (
                <Button onClick={onAdd}>
                  <Plus aria-hidden />
                  {addLabel}
                </Button>
              )}
              {onCheckout && (
                <>
                  <Button
                    variant="agent"
                    disabled={!canCheckout}
                    onClick={() => {
                      if (current) onCheckout(current.code)
                    }}
                  >
                    <Bot aria-hidden />
                    {checkoutLabel}
                  </Button>
                  <span className="min-w-0 text-xs text-muted-foreground">{checkoutHint}</span>
                </>
              )}
            </>
          ) : undefined
        }
      />
    </div>
  )
}

export { PromoCodesPane }
