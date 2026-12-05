import type { ComponentProps, ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { KeyValueList, KeyValueRow } from "../inspector"
import { Tag } from "../tag"
import { WalletFace, type WalletTone } from "../widgets/wallet-face"
import { SecretValue } from "./secret-value"
import { cardDigits, cardLast4, groupCardNumber, isCardExpired, parseCardExpiry } from "./vault"

export type CardField = "number" | "expiry" | "holder" | "cvc"

export interface CardViewLabels {
  card: (brand: string, last: string) => string
  number: string
  expires: string
  holder: string
  cvc: string
  billing: string
  expired: string
  copy: (field: string) => string
  copied: string
  reveal: string
  hide: string
  hidden: string
  numberEnding: (last: string) => string
}

export const defaultCardViewLabels: CardViewLabels = {
  card: (brand, last) => (last ? `${brand} card ending in ${last}` : `${brand} card`),
  number: "Number",
  expires: "Expires",
  holder: "Holder",
  cvc: "CVC",
  billing: "Billing",
  expired: "Expired",
  copy: (field) => `Copy ${field}`,
  copied: "Copied",
  reveal: "Reveal",
  hide: "Hide",
  hidden: "Hidden",
  numberEnding: (last) => (last ? `Number ending in ${last}` : "Number hidden"),
}

export interface CardViewProps extends Omit<ComponentProps<"div">, "children" | "onCopy"> {
  name: string
  brand: string
  number: string
  holder?: string
  expiry?: string
  cvc?: string
  billing?: ReactNode
  now?: number
  tone?: WalletTone
  revealed?: boolean
  defaultRevealed?: boolean
  onRevealedChange?: (revealed: boolean) => void
  onCopy?: (text: string, field: CardField) => void
  copiedField?: CardField | null
  labels?: Partial<CardViewLabels>
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return <KeyValueRow label={label} value={children} />
}

function CardView({
  name,
  brand,
  number,
  holder,
  expiry,
  cvc,
  billing,
  now,
  tone = "primary",
  revealed,
  defaultRevealed = false,
  onRevealedChange,
  onCopy,
  copiedField = null,
  labels: labelOverrides,
  className,
  ...props
}: CardViewProps) {
  const labels = { ...defaultCardViewLabels, ...labelOverrides }
  const [open, setOpen] = useControllable(revealed, defaultRevealed, onRevealedChange)
  const grouped = groupCardNumber(number)
  const last = cardLast4(number)
  const parsed = expiry ? parseCardExpiry(expiry) : null
  const expired = parsed !== null && now !== undefined && isCardExpired(parsed, now)
  const secret = {
    align: "end" as const,
    revealed: open,
    onRevealedChange: setOpen,
    revealLabel: labels.reveal,
    hideLabel: labels.hide,
    hiddenLabel: labels.hidden,
    copiedLabel: labels.copied,
  }
  return (
    <div
      data-slot="card-view"
      data-expired={expired || undefined}
      className={cn("grid min-w-0 gap-2", className)}
      {...props}
    >
      <WalletFace
        name={name}
        subtitle={brand}
        tone={tone}
        number={grouped}
        revealNumber={open}
        numberLabel={labels.numberEnding}
        aria-label={labels.card(brand, last)}
        role="img"
        className="max-w-80"
      >
        {(holder || expiry) && (
          <span className="flex min-w-0 justify-between gap-3 font-mono">
            <span className="min-w-0 truncate" dir="auto" title={holder}>
              {holder}
            </span>
            {expiry && <span className="shrink-0 tabular-nums">{expiry}</span>}
          </span>
        )}
      </WalletFace>
      <KeyValueList>
        <Row label={labels.number}>
          <SecretValue
            {...secret}
            label={labels.number}
            value={grouped}
            maskLength={12}
            copyLabel={labels.copy(labels.number)}
            copied={copiedField === "number"}
            onCopy={onCopy ? () => onCopy(cardDigits(number), "number") : undefined}
          />
        </Row>
        {expiry && (
          <Row label={labels.expires}>
            <span className="flex min-w-0 items-center justify-end gap-1.5">
              {expired && (
                <Tag tone="danger" size="sm">
                  {labels.expired}
                </Tag>
              )}
              <span className="font-mono tabular-nums">{expiry}</span>
            </span>
          </Row>
        )}
        {holder && (
          <Row label={labels.holder}>
            <span className="block min-w-0 truncate font-mono" dir="auto" title={holder}>
              {holder}
            </span>
          </Row>
        )}
        {cvc && (
          <Row label={labels.cvc}>
            <SecretValue
              {...secret}
              label={labels.cvc}
              value={cvc}
              maskLength={3}
              copyLabel={labels.copy(labels.cvc)}
              copied={copiedField === "cvc"}
              onCopy={onCopy ? (text) => onCopy(text, "cvc") : undefined}
            />
          </Row>
        )}
        {billing && <KeyValueRow label={labels.billing} value={billing} />}
      </KeyValueList>
    </div>
  )
}

export { CardView }
