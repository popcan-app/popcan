import { Check } from "lucide-react"
import type { ReactNode } from "react"
import { Button } from "../button"
import { CopyButton } from "../data-display/copy-button"
import { Dialog, DialogClose, DialogContent } from "../dialog"
import { Meter } from "../meter"
import type { ModuleMatrix } from "../widgets/code-matrix"
import { WidgetCode } from "../widgets/widget-code"
import type { OfferColors } from "./offer-fill"
import { OfferPicture } from "./offer-tile"

export const maxOfferTerms = 12

export interface OfferDetail extends OfferColors {
  id: string
  title: string
  text?: string
  details?: string
  image?: string
  mark?: string
  fallback?: string
  price?: string
  unit?: string
  oldPrice?: string
  saving?: string
  progress?: number
  fields?: readonly { id: string; label: string; value: string }[]
  terms?: readonly string[]
  state?: "off" | "turning" | "on"
  hint?: string
  code?: string
  bars?: readonly number[]
  modules?: ModuleMatrix
}

export interface OfferDialogProps {
  offer: OfferDetail | null
  onClose: () => void
  onTurnOn?: (id: string) => void
  actions?: ReactNode
  onCopy?: (code: string) => void
  turnOnLabel?: string
  turningOnLabel?: string
  onLabel?: string
  oldPriceLabel?: string
  progressLabel?: string
  codeLabel?: string
  copyLabel?: (code: string) => string
  closeLabel?: string
}

export interface OfferDialogLabels {
  turnOnLabel: string
  turningOnLabel: string
  onLabel: string
  oldPriceLabel: string
  progressLabel: string
  codeLabel: string
  copyLabel: (code: string) => string
  closeLabel: string
}

export const offerDialogLabels: OfferDialogLabels = {
  turnOnLabel: "Turn on",
  turningOnLabel: "Turning on",
  onLabel: "On",
  oldPriceLabel: "instead of",
  progressLabel: "Progress",
  codeLabel: "Code of the offer",
  copyLabel: (code) => `Copy ${code}`,
  closeLabel: "Close",
}

function OfferDialog({
  offer: o,
  onClose,
  onTurnOn,
  actions,
  onCopy,
  turnOnLabel = offerDialogLabels.turnOnLabel,
  turningOnLabel = offerDialogLabels.turningOnLabel,
  onLabel = offerDialogLabels.onLabel,
  oldPriceLabel = offerDialogLabels.oldPriceLabel,
  progressLabel = offerDialogLabels.progressLabel,
  codeLabel = offerDialogLabels.codeLabel,
  copyLabel = offerDialogLabels.copyLabel,
  closeLabel = offerDialogLabels.closeLabel,
}: OfferDialogProps) {
  const terms = [...new Set(o?.terms ?? [])].slice(0, maxOfferTerms)
  const turning = o?.state === "turning"
  return (
    <Dialog open={o !== null} onOpenChange={(open) => (open ? undefined : onClose())}>
      {o && (
        <DialogContent
          data-slot="offer-dialog"
          title={o.title}
          closeLabel={closeLabel}
          footer={
            <>
              {(o.state === "off" || turning) && onTurnOn && (
                <Button variant="agent" loading={turning} onClick={() => onTurnOn(o.id)}>
                  {turning ? turningOnLabel : turnOnLabel}
                </Button>
              )}
              {actions}
              <DialogClose asChild>
                <Button variant="ghost">{closeLabel}</Button>
              </DialogClose>
            </>
          }
        >
          <div className="grid min-w-0 gap-3">
            <OfferPicture
              id={o.id}
              image={o.image}
              mark={o.mark}
              fallback={o.fallback}
              color={o.color}
              paint={o.paint}
              size="dialog"
              className="rounded-xl"
            />
            {o.text && (
              <p dir="auto" className="min-w-0 text-muted-foreground [overflow-wrap:anywhere]">
                {o.text}
              </p>
            )}
            {(o.price || o.oldPrice) && (
              <p className="flex min-w-0 flex-wrap items-baseline gap-x-2.25 tabular-nums">
                {o.price && (
                  <b
                    dir="auto"
                    className="text-3xl leading-tight font-semibold tracking-tight [overflow-wrap:anywhere]"
                  >
                    {o.price}
                  </b>
                )}
                {o.unit && <span className="text-muted-foreground">{o.unit}</span>}
                {o.oldPrice && (
                  <span className="text-base text-muted-foreground">
                    <span className="sr-only">{oldPriceLabel} </span>
                    <s dir="auto">{o.oldPrice}</s>
                  </span>
                )}
                {o.saving && <span className="font-medium text-ok">{o.saving}</span>}
              </p>
            )}
            {o.progress !== undefined && <Meter value={o.progress} label={progressLabel} tone="ok" />}
            {o.details && (
              <p dir="auto" className="min-w-0 whitespace-pre-line [overflow-wrap:anywhere]">
                {o.details}
              </p>
            )}
            {(o.bars || o.modules || o.code) && (
              <div data-slot="offer-dialog-code" className="grid min-w-0 justify-items-center gap-2">
                {o.bars ? (
                  <WidgetCode kind="barcode" bars={o.bars} label={codeLabel} className="w-full max-w-80" />
                ) : (
                  o.modules && <WidgetCode kind="qr" modules={o.modules} label={codeLabel} className="w-44 flex-none" />
                )}
                {o.code && (
                  <span className="flex max-w-full min-w-0 items-center gap-1">
                    <code className="min-w-0 font-mono text-base [overflow-wrap:anywhere]" dir="ltr">
                      {o.code}
                    </code>
                    {onCopy && <CopyButton copyLabel={copyLabel(o.code)} onClick={() => onCopy(o.code ?? "")} />}
                  </span>
                )}
              </div>
            )}
            {o.fields && o.fields.length > 0 && (
              <dl className="grid min-w-0 gap-2.5 border-y border-border py-2.75">
                {o.fields.map((f) => (
                  <div key={f.id} className="flex min-w-0 justify-between gap-4">
                    <dt dir="auto" className="min-w-0 text-muted-foreground [overflow-wrap:anywhere]">
                      {f.label}
                    </dt>
                    <dd dir="auto" className="min-w-0 text-end [overflow-wrap:anywhere]">
                      {f.value}
                    </dd>
                  </div>
                ))}
              </dl>
            )}
            {terms.length > 0 && (
              <ul className="grid min-w-0 list-disc gap-1 ps-4 text-muted-foreground">
                {terms.map((term) => (
                  <li key={term} dir="auto" className="min-w-0 [overflow-wrap:anywhere]">
                    {term}
                  </li>
                ))}
              </ul>
            )}
            {o.state === "on" && (
              <p className="flex items-center gap-1.5 font-medium text-ok [&_svg]:size-4">
                <Check aria-hidden />
                {onLabel}
              </p>
            )}
            {o.hint && <p className="min-w-0 text-ok">{o.hint}</p>}
          </div>
        </DialogContent>
      )}
    </Dialog>
  )
}

export { OfferDialog }
