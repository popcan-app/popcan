import { Check, Eye, Percent, RefreshCw } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { isPaint, paintInk } from "../launcher/tint"
import { paintStyle } from "../widgets/wallet-face"
import { Button } from "../button"
import { CopyButton } from "../data-display/copy-button"
import { Dialog, DialogClose, DialogContent } from "../dialog"
import { Tag, type TagProps } from "../tag"
import { ActorTag } from "../vault/actor-tag"
import type { ActorKind } from "../vault/vault"
import type { ModuleMatrix } from "../widgets/code-matrix"
import { WidgetCode } from "../widgets/widget-code"

export type OfferKind = "activate" | "code" | "coupon" | "info"
export type OfferState = "todo" | "activating" | "done" | "later" | "info"
export type OfferTone = "neutral" | "primary" | "agent" | "ok" | "warn" | "danger"

export const maxOfferTerms = 12

export interface Offer {
  id: string
  kind: OfferKind
  state: OfferState
  title: string
  badge: string
  text: string
  until: string
  icon: ReactNode
  tone: OfferTone
  source: ActorKind
  sourceDetail?: string
  details?: string
  terms?: readonly string[]
  code?: string
  modules?: ModuleMatrix
  bars?: readonly number[]
  image?: string
  paint?: string
}

const kindTones: Record<OfferKind, NonNullable<TagProps["tone"]>> = {
  activate: "agent",
  code: "primary",
  coupon: "ok",
  info: "neutral",
}

const artTones: Record<OfferTone, string> = {
  neutral: "bg-muted-foreground",
  primary: "bg-primary",
  agent: "bg-agent",
  ok: "bg-ok",
  warn: "bg-warn",
  danger: "bg-danger",
}

export interface OfferArtProps extends Omit<ComponentProps<"span">, "children"> {
  tone: OfferTone
  icon: ReactNode
  badge: string
  image?: string
  paint?: string
  size?: "card" | "dialog"
}

function OfferArt({ tone, icon, badge, image, paint, size = "card", className, style, ...props }: OfferArtProps) {
  const big = size === "dialog"
  const painted = !image && isPaint(paint) ? paint : undefined
  return (
    <span
      data-slot="offer-art"
      data-tone={painted ? undefined : tone}
      data-image={image ? "" : undefined}
      data-paint={painted ? "" : undefined}
      aria-hidden
      style={paintStyle(painted, style)}
      className={cn(
        "squircle relative isolate grid w-full shrink-0 place-items-center overflow-hidden",
        big ? "aspect-[16/7] rounded-2xl" : "aspect-[2/1]",
        image
          ? "text-paper bg-paper"
          : painted
            ? cn("bg-(--wf)", paintInk(painted) === "dark" ? "text-app-ink-dark" : "text-app-ink")
            : cn("text-paper", artTones[tone]),
        className,
      )}
      {...props}
    >
      {image ? (
        <img
          src={image}
          alt=""
          loading="lazy"
          decoding="async"
          referrerPolicy="no-referrer"
          draggable={false}
          className="absolute inset-0 -z-10 size-full object-contain"
        />
      ) : (
        <>
          <span className="absolute inset-0 -z-10 bg-linear-145 from-paper/12 to-stage/22" />
          <span className="absolute -end-1/4 -top-1/2 -z-10 aspect-square w-3/4 rounded-full bg-paper/15" />
          <span
            className={cn(
              "squircle relative grid -rotate-6 place-items-center bg-paper/18 shadow-raise",
              big ? "size-18 rounded-3xl [&_svg]:size-9.5" : "size-14 rounded-2xl [&_svg]:size-7.5",
            )}
          >
            {icon}
          </span>
        </>
      )}
      <span
        className={cn(
          "absolute start-2.5 top-2.5 max-w-[80%] truncate rounded-full bg-paper/92 font-bold tracking-tight text-paper-foreground tabular-nums",
          big ? "px-3 py-1 text-title" : "px-2.25 py-0.75 text-xs",
        )}
        dir="auto"
      >
        {badge}
      </span>
    </span>
  )
}

export interface OfferKindLabels {
  activate: string
  code: string
  coupon: string
  info: string
}

export interface OfferCardProps extends Omit<ComponentProps<"article">, "children"> {
  offer: Offer
  onActivate: (id: string) => void
  onOpen: (id: string) => void
  kindLabels?: OfferKindLabels
  activateLabel?: string
  activatingLabel?: string
  activatedLabel?: string
  laterLabel?: string
  showCodeLabel?: string
  showCouponLabel?: string
  detailsLabel?: string
  openLabel?: (title: string) => string
}

export interface OfferCardLabels {
  kindLabels: OfferKindLabels
  activateLabel: string
  activatingLabel: string
  activatedLabel: string
  laterLabel: string
  showCodeLabel: string
  showCouponLabel: string
  detailsLabel: string
  openLabel: (title: string) => string
}

export const offerCardLabels: OfferCardLabels = {
  kindLabels: { activate: "To activate", code: "Code", coupon: "Coupon", info: "Info" },
  activateLabel: "Activate",
  activatingLabel: "Activating",
  activatedLabel: "Activated",
  laterLabel: "Not yet",
  showCodeLabel: "Show code",
  showCouponLabel: "Show at till",
  detailsLabel: "Details",
  openLabel: (title) => `${title}, details`,
}

function OfferCard({
  offer,
  onActivate,
  onOpen,
  kindLabels = offerCardLabels.kindLabels,
  activateLabel = offerCardLabels.activateLabel,
  activatingLabel = offerCardLabels.activatingLabel,
  activatedLabel = offerCardLabels.activatedLabel,
  laterLabel = offerCardLabels.laterLabel,
  showCodeLabel = offerCardLabels.showCodeLabel,
  showCouponLabel = offerCardLabels.showCouponLabel,
  detailsLabel = offerCardLabels.detailsLabel,
  openLabel = offerCardLabels.openLabel,
  className,
  ...props
}: OfferCardProps) {
  const open = () => onOpen(offer.id)
  const detailsId = useId()
  let action: ReactNode
  if (offer.state === "done") {
    action = (
      <Tag tone="ok">
        <Check aria-hidden />
        {activatedLabel}
      </Tag>
    )
  } else if (offer.state === "later") {
    action = <Tag>{laterLabel}</Tag>
  } else if (offer.state === "activating") {
    action = (
      <Tag tone="agent">
        <RefreshCw aria-hidden className="motion-safe:animate-spin" />
        {activatingLabel}
      </Tag>
    )
  } else if (offer.kind === "activate") {
    action = (
      <Button size="sm" variant="agent" onClick={() => onActivate(offer.id)}>
        {activateLabel}
      </Button>
    )
  } else if (offer.kind === "code") {
    action = (
      <Button size="sm" onClick={open}>
        <Percent aria-hidden />
        {showCodeLabel}
      </Button>
    )
  } else if (offer.kind === "coupon") {
    action = (
      <Button size="sm" onClick={open}>
        <Eye aria-hidden />
        {showCouponLabel}
      </Button>
    )
  } else {
    action = (
      <Button size="sm" variant="ghost" onClick={open}>
        {detailsLabel}
      </Button>
    )
  }
  return (
    <article
      data-slot="offer-card"
      data-state={offer.state}
      data-kind={offer.kind}
      className={cn(
        "squircle grid min-w-0 grid-rows-[auto_1fr_auto] overflow-hidden rounded-2xl bg-card text-card-foreground shadow-tile",
        offer.state === "later" && "bg-surface-2",
        (offer.state === "done" || offer.state === "later") && "[&_[data-slot=offer-art]]:saturate-50",
        className,
      )}
      {...props}
    >
      <button
        type="button"
        onClick={open}
        aria-label={openLabel(offer.title)}
        aria-describedby={detailsId}
        className="grid min-w-0 content-start text-start outline-hidden focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring"
      >
        <OfferArt tone={offer.tone} icon={offer.icon} badge={offer.badge} image={offer.image} paint={offer.paint} />
        <span id={detailsId} className="grid min-w-0 gap-0.75 px-3 pt-2.5 pb-1">
          <span className="sr-only">{offer.badge}</span>
          <span className="flex min-w-0 items-center justify-between gap-1.5">
            <Tag tone={kindTones[offer.kind]}>{kindLabels[offer.kind]}</Tag>
            <span className="min-w-0 truncate text-2xs text-muted-foreground tabular-nums" title={offer.until}>
              {offer.until}
            </span>
          </span>
          <span className="min-w-0 text-sm leading-snug font-semibold [overflow-wrap:anywhere]" dir="auto">
            {offer.title}
          </span>
          <span className="line-clamp-2 min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
            {offer.text}
          </span>
        </span>
      </button>
      <div className="flex min-w-0 flex-wrap items-center gap-1.5 px-3 pt-1.5 pb-3">
        <ActorTag actor={offer.source} size="sm" />
        <span className="ms-auto flex max-w-full min-w-0">{action}</span>
        <span role="status" className="sr-only">
          {offer.state === "activating" ? activatingLabel : ""}
        </span>
      </div>
    </article>
  )
}

export interface OfferDialogProps {
  offer: Offer | null
  onClose: () => void
  onActivate: (id: string) => void
  onRedeem?: (id: string) => void
  onOpenInApp?: (id: string) => void
  onCopy?: (code: string) => void
  kindLabels?: OfferKindLabels
  activateLabel?: string
  redeemLabel?: string
  openInAppLabel?: string
  closeLabel?: string
  codeLabel?: string
  offerCodeLabel?: string
  couponCodeLabel?: string
  couponHint?: string
  copyLabel?: (code: string) => string
  foundByLabel?: string
}

export interface OfferDialogLabels {
  kindLabels: OfferKindLabels
  activateLabel: string
  redeemLabel: string
  openInAppLabel: string
  closeLabel: string
  codeLabel: string
  offerCodeLabel: string
  couponCodeLabel: string
  couponHint: string
  copyLabel: (code: string) => string
  foundByLabel: string
}

export const offerDialogLabels: OfferDialogLabels = {
  kindLabels: offerCardLabels.kindLabels,
  activateLabel: "Activate",
  redeemLabel: "Use in the app",
  openInAppLabel: "Open in the app",
  closeLabel: "Close",
  codeLabel: "Code",
  offerCodeLabel: "Offer code",
  couponCodeLabel: "Coupon code",
  couponHint: "Turn the brightness up and show it to the cashier.",
  copyLabel: (code) => `Copy ${code}`,
  foundByLabel: "Found by",
}

function OfferDialog({
  offer,
  onClose,
  onActivate,
  onRedeem,
  onOpenInApp,
  onCopy,
  kindLabels = offerDialogLabels.kindLabels,
  activateLabel = offerDialogLabels.activateLabel,
  redeemLabel = offerDialogLabels.redeemLabel,
  openInAppLabel = offerDialogLabels.openInAppLabel,
  closeLabel = offerDialogLabels.closeLabel,
  codeLabel = offerDialogLabels.codeLabel,
  offerCodeLabel = offerDialogLabels.offerCodeLabel,
  couponCodeLabel = offerDialogLabels.couponCodeLabel,
  couponHint = offerDialogLabels.couponHint,
  copyLabel = offerDialogLabels.copyLabel,
  foundByLabel = offerDialogLabels.foundByLabel,
}: OfferDialogProps) {
  const terms = [...new Set(offer?.terms ?? [])].slice(0, maxOfferTerms)
  return (
    <Dialog open={offer !== null} onOpenChange={(open) => (open ? undefined : onClose())}>
      {offer && (
        <DialogContent
          data-slot="offer-dialog"
          title={offer.title}
          closeLabel={closeLabel}
          footer={
            <>
              {offer.kind === "activate" && offer.state === "todo" && (
                <Button
                  variant="agent"
                  onClick={() => {
                    onActivate(offer.id)
                    onClose()
                  }}
                >
                  {activateLabel}
                </Button>
              )}
              {offer.kind === "code" && onRedeem && (
                <Button variant="primary" onClick={() => onRedeem(offer.id)}>
                  {redeemLabel}
                </Button>
              )}
              {offer.kind === "info" && onOpenInApp && (
                <Button variant="primary" onClick={() => onOpenInApp(offer.id)}>
                  {openInAppLabel}
                </Button>
              )}
              <DialogClose asChild>
                <Button>{closeLabel}</Button>
              </DialogClose>
            </>
          }
        >
          <div className="grid min-w-0 gap-3">
            <OfferArt
              tone={offer.tone}
              icon={offer.icon}
              badge={offer.badge}
              image={offer.image}
              paint={offer.paint}
              size="dialog"
            />
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              <Tag tone={kindTones[offer.kind]}>{kindLabels[offer.kind]}</Tag>
              <span className="min-w-0 text-xs text-muted-foreground tabular-nums">{offer.until}</span>
            </div>
            <p className="min-w-0 [overflow-wrap:anywhere]" dir="auto">
              {offer.details ?? offer.text}
            </p>
            {offer.kind !== "coupon" && (offer.code || offer.bars || offer.modules) && (
              <div data-slot="offer-dialog-code" className="flex min-w-0 flex-wrap items-center gap-3">
                {offer.bars ? (
                  <WidgetCode kind="barcode" bars={offer.bars} label={offerCodeLabel} className="w-48 flex-none" />
                ) : (
                  offer.modules && (
                    <WidgetCode kind="qr" modules={offer.modules} label={offerCodeLabel} className="w-28 flex-none" />
                  )
                )}
                {offer.code && (
                  <div className="grid min-w-0 gap-1">
                    <span className="text-xs text-muted-foreground">{codeLabel}</span>
                    <span className="flex min-w-0 items-center gap-1">
                      <code className="min-w-0 truncate font-mono text-base" dir="ltr" title={offer.code}>
                        {offer.code}
                      </code>
                      {onCopy && (
                        <CopyButton copyLabel={copyLabel(offer.code)} onClick={() => onCopy(offer.code ?? "")} />
                      )}
                    </span>
                  </div>
                )}
              </div>
            )}
            {offer.kind === "coupon" && (offer.bars || offer.modules) && (
              <div data-slot="offer-dialog-coupon" className="grid min-w-0 justify-items-center gap-2">
                {offer.bars ? (
                  <WidgetCode
                    kind="barcode"
                    bars={offer.bars}
                    label={couponCodeLabel}
                    caption={offer.code}
                    className="w-full max-w-72"
                  />
                ) : (
                  <WidgetCode kind="qr" modules={offer.modules} label={couponCodeLabel} className="w-40 flex-none" />
                )}
                <span className="text-center text-xs text-muted-foreground">{couponHint}</span>
              </div>
            )}
            {terms.length > 0 && (
              <ul className="grid min-w-0 gap-1">
                {terms.map((term) => (
                  <li
                    key={term}
                    className="flex min-w-0 items-start gap-2 [&_svg]:mt-0.5 [&_svg]:size-3.5 [&_svg]:shrink-0 [&_svg]:text-ok"
                  >
                    <Check aria-hidden />
                    <span className="min-w-0 [overflow-wrap:anywhere]" dir="auto">
                      {term}
                    </span>
                  </li>
                ))}
              </ul>
            )}
            <p className="flex min-w-0 flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
              <span>{foundByLabel}</span>
              <ActorTag actor={offer.source} size="sm" />
              {offer.sourceDetail && (
                <span className="min-w-0 [overflow-wrap:anywhere]" dir="auto">
                  {offer.sourceDetail}
                </span>
              )}
            </p>
          </div>
        </DialogContent>
      )}
    </Dialog>
  )
}

export { OfferArt, OfferCard, OfferDialog }
