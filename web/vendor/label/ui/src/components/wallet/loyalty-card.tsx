import { motion, useReducedMotionConfig } from "motion/react"
import { RadioGroup as RadioGroupPrimitive } from "radix-ui"
import { useMemo, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { spring } from "../../motion/tokens"
import { usePress } from "../../motion/use-press"
import type { AppColor } from "../launcher/tint"
import { WalletFace, WalletStamps, type WalletFaceProps, type WalletTone } from "../widgets/wallet-face"
import type { ModuleMatrix } from "../widgets/code-matrix"
import { WidgetCode } from "../widgets/widget-code"

export const maxLoyaltyCards = 50

export interface LoyaltyCard {
  id: string
  name: string
  kind: string
  balance: string
  unit?: string
  note?: string
  tier?: string
  color?: AppColor
  paint?: string
  tone?: WalletTone
  logo?: ReactNode
  number?: string
  stamps?: { have: number; of: number }
}

export interface LoyaltyCardFaceProps extends Omit<WalletFaceProps, "name" | "children" | "code" | "color"> {
  card: LoyaltyCard
  bars?: readonly number[]
  modules?: ModuleMatrix
  codeLabel?: string
  stampsLabel?: (have: number, of: number) => string
}

export interface LoyaltyCardFaceLabels {
  codeLabel: string
  stampsLabel: (have: number, of: number) => string
}

export const loyaltyCardFaceLabels: LoyaltyCardFaceLabels = {
  codeLabel: "Card barcode",
  stampsLabel: (have, of) => `${have} of ${of} stamps`,
}

function LoyaltyCardFace({
  card,
  bars,
  modules,
  compact = false,
  codeLabel = loyaltyCardFaceLabels.codeLabel,
  stampsLabel = loyaltyCardFaceLabels.stampsLabel,
  ...props
}: LoyaltyCardFaceProps) {
  const code = useMemo(() => {
    if (compact) return undefined
    if (bars && bars.length > 0)
      return <WidgetCode kind="barcode" bars={bars} label={codeLabel} caption={card.number} />
    if (modules && modules.length > 0)
      return <WidgetCode kind="qr" modules={modules} label={codeLabel} caption={card.number} className="max-w-32" />
    return undefined
  }, [bars, modules, card.number, codeLabel, compact])
  return (
    <WalletFace
      data-card={card.id}
      name={card.name}
      subtitle={card.tier ? [card.kind, card.tier].filter(Boolean).join(", ") : card.kind}
      color={card.color}
      paint={card.paint}
      tone={card.tone}
      logo={card.logo}
      balance={card.balance}
      unit={card.unit}
      compact={compact}
      code={code}
      {...props}
    >
      {card.stamps ? (
        <WalletStamps
          have={card.stamps.have}
          of={card.stamps.of}
          label={stampsLabel(card.stamps.have, card.stamps.of)}
        />
      ) : (
        card.note
      )}
    </WalletFace>
  )
}

function LoyaltyCardStackItem({ card }: { card: LoyaltyCard }) {
  const press = usePress<HTMLButtonElement>({ tilt: 1.5, scale: 0.985, lift: 0 })
  const reduced = useReducedMotionConfig() ?? false
  return (
    <RadioGroupPrimitive.Item value={card.id} asChild>
      <motion.button
        type="button"
        data-slot="loyalty-card-stack-item"
        layout={reduced ? false : "position"}
        transition={spring.ui}
        style={press.style}
        onPointerDown={press.handlers.onPointerDown}
        onPointerMove={press.handlers.onPointerMove}
        onPointerUp={press.handlers.onPointerUp}
        onPointerCancel={press.handlers.onPointerCancel}
        onPointerEnter={press.handlers.onPointerEnter}
        onPointerLeave={press.handlers.onPointerLeave}
        onKeyDown={press.handlers.onKeyDown}
        onKeyUp={press.handlers.onKeyUp}
        onBlur={press.handlers.onBlur}
        className={cn(
          "relative -mt-13 block w-full min-w-0 rounded-2xl text-start outline-hidden first:mt-0",
          "transition-[translate] not-disabled:hover:-translate-y-1 motion-reduce:transition-none",
          "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring",
          "data-[state=checked]:mb-14 data-[state=checked]:outline-2 data-[state=checked]:outline-offset-2 data-[state=checked]:outline-ring",
          "[[data-state=checked]+&]:mt-0",
        )}
      >
        <LoyaltyCardFace card={card} compact />
      </motion.button>
    </RadioGroupPrimitive.Item>
  )
}

export interface LoyaltyCardStackProps extends Omit<
  ComponentProps<"div">,
  "children" | "onSelect" | "defaultValue" | "dir"
> {
  cards: readonly LoyaltyCard[]
  selectedId?: string
  onSelect: (id: string) => void
  label?: string
  emptyText?: string
  dir?: "ltr" | "rtl"
}

export interface LoyaltyCardStackLabels {
  label: string
  emptyText: string
}

export const loyaltyCardStackLabels: LoyaltyCardStackLabels = {
  label: "Cards",
  emptyText: "No cards yet",
}

function LoyaltyCardStack({
  cards,
  selectedId,
  onSelect,
  label = loyaltyCardStackLabels.label,
  emptyText = loyaltyCardStackLabels.emptyText,
  dir,
  className,
  ...props
}: LoyaltyCardStackProps) {
  if (cards.length === 0) {
    return (
      <div
        data-slot="loyalty-card-stack"
        data-empty=""
        dir={dir}
        className={cn(
          "grid min-h-24 min-w-0 place-items-center rounded-2xl border border-dashed border-border p-4 text-center text-sm text-muted-foreground",
          className,
        )}
        {...props}
      >
        {emptyText}
      </div>
    )
  }
  return (
    <RadioGroupPrimitive.Root
      data-slot="loyalty-card-stack"
      aria-label={label}
      dir={dir}
      value={selectedId ?? ""}
      onValueChange={onSelect}
      className={cn("grid min-w-0", className)}
      {...props}
    >
      {cards.slice(0, maxLoyaltyCards).map((card) => (
        <LoyaltyCardStackItem key={card.id} card={card} />
      ))}
    </RadioGroupPrimitive.Root>
  )
}

export { LoyaltyCardFace, LoyaltyCardStack }
