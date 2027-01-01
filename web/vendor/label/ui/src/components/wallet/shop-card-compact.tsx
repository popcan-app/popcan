import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { appInitial } from "../launcher/tint"
import type { ModuleMatrix } from "../widgets/code-matrix"
import { walletTiles } from "../widgets/wallet-face"
import { WidgetCode } from "../widgets/widget-code"
import { offerFill, type OfferColors } from "./offer-fill"

export interface ShopCardCompactProps extends Omit<ComponentProps<"div">, "children" | "color">, OfferColors {
  name: string
  subtitle?: string
  balance?: string
  unit?: string
  logo?: ReactNode
  number?: string
  bars?: readonly number[]
  modules?: ModuleMatrix
  codeOpen?: boolean
  onCodeOpenChange?: (open: boolean) => void
  showCodeLabel?: string
  hideCodeLabel?: string
  codeLabel?: string
}

export interface ShopCardCompactLabels {
  showCodeLabel: string
  hideCodeLabel: string
  codeLabel: string
}

export const shopCardCompactLabels: ShopCardCompactLabels = {
  showCodeLabel: "Show code",
  hideCodeLabel: "Hide code",
  codeLabel: "Card barcode",
}

function ShopCardCompact({
  name,
  subtitle,
  balance,
  unit,
  logo,
  number,
  bars,
  modules,
  color,
  paint,
  codeOpen = false,
  onCodeOpenChange,
  showCodeLabel = shopCardCompactLabels.showCodeLabel,
  hideCodeLabel = shopCardCompactLabels.hideCodeLabel,
  codeLabel = shopCardCompactLabels.codeLabel,
  className,
  style,
  ...props
}: ShopCardCompactProps) {
  const id = useId()
  const fill = offerFill(name, { color, paint })
  const code = bars?.length ? (
    <WidgetCode kind="barcode" bars={bars} label={codeLabel} caption={number} />
  ) : modules?.length ? (
    <WidgetCode kind="qr" modules={modules} label={codeLabel} caption={number} className="mx-auto max-w-44" />
  ) : undefined
  return (
    <div
      data-slot="shop-card-compact"
      style={{ ...fill.style, ...style }}
      className={cn("grid min-w-0 gap-3 rounded-xl px-3.5 py-3.25", fill.className, className)}
      {...props}
    >
      <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2">
        <span
          aria-hidden
          className={cn(
            "grid size-10 shrink-0 place-items-center overflow-hidden rounded-lg font-semibold",
            walletTiles[fill.ink],
          )}
        >
          {logo ?? appInitial(name)}
        </span>
        <span className="grid min-w-24 flex-1 leading-tight">
          <span dir="auto" title={name} className="truncate text-base font-semibold">
            {name}
          </span>
          {subtitle && (
            <span dir="auto" title={subtitle} className="truncate text-xs">
              {subtitle}
            </span>
          )}
        </span>
        {balance && (
          <span className="grid max-w-1/2 min-w-0 justify-items-end leading-tight tabular-nums">
            <b dir="auto" className="max-w-full truncate text-xl font-semibold" title={balance}>
              {balance}
            </b>
            {unit && (
              <span dir="auto" className="max-w-full truncate text-xs" title={unit}>
                {unit}
              </span>
            )}
          </span>
        )}
        {code && onCodeOpenChange && (
          <Button
            variant="flat"
            aria-expanded={codeOpen}
            aria-controls={codeOpen ? id : undefined}
            onClick={() => onCodeOpenChange(!codeOpen)}
            className="min-h-8 bg-paper text-paper-foreground max-md:min-h-11"
          >
            {codeOpen ? hideCodeLabel : showCodeLabel}
          </Button>
        )}
      </div>
      {code && codeOpen && (
        <div id={id} className="min-w-0">
          {code}
        </div>
      )}
    </div>
  )
}

export { ShopCardCompact }
