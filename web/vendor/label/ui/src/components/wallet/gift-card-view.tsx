import { Gift } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { KeyValueGrid } from "../data-display/key-value-grid"
import type { AppColor } from "../launcher/tint"
import { Meter } from "../meter"
import { WalletFace, type WalletTone } from "../widgets/wallet-face"
import { WalletDetailFooter } from "./wallet-detail"

const giftIcon = <Gift />

export interface GiftCardViewProps extends Omit<ComponentProps<"div">, "children" | "color"> {
  name: string
  number?: string
  color?: AppColor
  tone?: WalletTone
  logo?: ReactNode
  balance: string
  total: string
  left: number
  of: number
  validUntil: string
  pinSlug?: string
  actions?: ReactNode
  source?: ReactNode
  leftOfText?: (total: string) => string
  balanceMeterLabel?: string
  validUntilLabel?: string
  pinLabel?: string
  pinKeptText?: string
}

export interface GiftCardViewLabels {
  leftOfText: (total: string) => string
  balanceMeterLabel: string
  validUntilLabel: string
  pinLabel: string
  pinKeptText: string
}

export const giftCardViewLabels: GiftCardViewLabels = {
  leftOfText: (total) => `left of ${total}`,
  balanceMeterLabel: "Balance left",
  validUntilLabel: "Valid until",
  pinLabel: "PIN",
  pinKeptText: "Kept in Passwords as",
}

function GiftCardView({
  name,
  number,
  color,
  tone,
  logo = giftIcon,
  balance,
  total,
  left,
  of,
  validUntil,
  pinSlug,
  actions,
  source,
  leftOfText = giftCardViewLabels.leftOfText,
  balanceMeterLabel = giftCardViewLabels.balanceMeterLabel,
  validUntilLabel = giftCardViewLabels.validUntilLabel,
  pinLabel = giftCardViewLabels.pinLabel,
  pinKeptText = giftCardViewLabels.pinKeptText,
  className,
  ...props
}: GiftCardViewProps) {
  return (
    <div data-slot="gift-card-view" className={cn("grid min-w-0 content-start gap-4", className)} {...props}>
      <div className="grid min-w-0 gap-4 lg:grid-cols-[minmax(0,24rem)_minmax(0,1fr)]">
        <WalletFace
          name={name}
          subtitle={number}
          color={color}
          tone={tone}
          logo={logo}
          balance={balance}
          unit={leftOfText(total)}
        >
          <Meter value={left} max={of} label={balanceMeterLabel} tone="ok" className="mt-2 bg-current/20" />
        </WalletFace>
        <div className="grid min-w-0 content-start gap-3">
          <KeyValueGrid
            items={[
              { id: "valid", label: validUntilLabel, value: validUntil },
              {
                id: "pin",
                label: pinLabel,
                value: pinSlug ? (
                  <span className="[overflow-wrap:anywhere]">
                    {pinKeptText}{" "}
                    <code className="font-mono" dir="ltr">
                      {pinSlug}
                    </code>
                  </span>
                ) : undefined,
              },
            ]}
          />
          <WalletDetailFooter actions={actions} />
        </div>
      </div>
      <WalletDetailFooter source={source} />
    </div>
  )
}

export { GiftCardView }
