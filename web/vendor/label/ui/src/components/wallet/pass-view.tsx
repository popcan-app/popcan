import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { KeyValueGrid } from "../data-display/key-value-grid"
import type { AppColor } from "../launcher/tint"
import { Meter } from "../meter"
import { Pill } from "../tag"
import { WalletFace, type WalletTone } from "../widgets/wallet-face"
import { WalletDetailFooter } from "./wallet-detail"

export const maxPassFields = 12

const noFields: readonly PassField[] = []

export interface PassField {
  label: string
  value: string
}

export interface PassViewProps extends Omit<ComponentProps<"div">, "children" | "color"> {
  name: string
  subtitle?: string
  color?: AppColor
  tone?: WalletTone
  logo?: ReactNode
  value: string
  detail?: string
  used?: number
  usedLabel?: string
  live?: boolean
  fields?: readonly PassField[]
  actions?: ReactNode
  source?: ReactNode
  liveLabel?: string
}

export interface PassViewLabels {
  usedLabel: string
  liveLabel: string
}

export const passViewLabels: PassViewLabels = {
  usedLabel: "Used",
  liveLabel: "Live",
}

function PassView({
  name,
  subtitle,
  color,
  tone,
  logo,
  value,
  detail,
  used,
  usedLabel = passViewLabels.usedLabel,
  live = false,
  fields = noFields,
  actions,
  source,
  liveLabel = passViewLabels.liveLabel,
  className,
  ...props
}: PassViewProps) {
  return (
    <div data-slot="pass-view" className={cn("grid min-w-0 content-start gap-4", className)} {...props}>
      <div className="grid min-w-0 gap-4 lg:grid-cols-[minmax(0,24rem)_minmax(0,1fr)]">
        <WalletFace name={name} subtitle={subtitle} color={color} tone={tone} logo={logo}>
          <div className="grid min-w-0 gap-1.5">
            <span className="flex min-w-0 flex-wrap items-center gap-2">
              <span className="min-w-0 truncate text-3xl font-semibold tabular-nums" title={value}>
                {value}
              </span>
              {live && (
                <Pill tone="agent" live>
                  {liveLabel}
                </Pill>
              )}
            </span>
            {detail && <span dir="auto">{detail}</span>}
            {used !== undefined && <Meter value={used} label={usedLabel} tone="warn" className="bg-current/20" />}
          </div>
        </WalletFace>
        <div className="grid min-w-0 content-start gap-3">
          {fields.length > 0 && (
            <KeyValueGrid
              items={fields.slice(0, maxPassFields).map((field) => ({
                id: field.label,
                label: field.label,
                value: field.value,
              }))}
            />
          )}
          <WalletDetailFooter actions={actions} />
        </div>
      </div>
      <WalletDetailFooter source={source} />
    </div>
  )
}

export { PassView }
