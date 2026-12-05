import { TriangleAlert } from "lucide-react"
import { useId, useState, type ReactNode } from "react"
import { Button } from "../button"
import { Callout } from "../callout"
import { Checkbox } from "../checkbox"
import { Dialog, DialogClose, DialogContent, DialogTrigger, type DialogContentProps } from "../dialog"

export interface RiskAcceptDialogLabels {
  cancelLabel: string
}

export const riskAcceptDialogLabels: RiskAcceptDialogLabels = {
  cancelLabel: "Cancel",
}

export interface RiskAcceptDialogProps extends Omit<
  DialogContentProps,
  "title" | "children" | "footer" | "description"
> {
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  trigger?: ReactNode
  title: ReactNode
  description?: ReactNode
  risksTitle?: ReactNode
  risks: readonly string[]
  acknowledgement: ReactNode
  acceptLabel: string
  cancelLabel?: string
  disabledReason?: string
  accepting?: boolean
  onAccept: () => void
  onCancel?: () => void
}

const maxRisks = 12
const warnIcon = <TriangleAlert />

export interface RiskAcceptBodyProps {
  risksTitle?: ReactNode
  risks: readonly string[]
  acknowledgement: ReactNode
  acceptLabel: string
  cancelLabel: string
  disabledReason?: string
  accepting: boolean
  onAccept: () => void
  onCancel?: () => void
}

function RiskAcceptBody({
  risksTitle,
  risks,
  acknowledgement,
  acceptLabel,
  cancelLabel,
  disabledReason,
  accepting,
  onAccept,
  onCancel,
}: RiskAcceptBodyProps) {
  const base = useId()
  const checkId = `${base}-check`
  const reasonId = `${base}-reason`
  const [accepted, setAccepted] = useState(false)
  const shown = [...new Set(risks.slice(0, maxRisks * 4))].slice(0, maxRisks)
  return (
    <div className="grid min-w-0 gap-3.5">
      {shown.length > 0 && (
        <Callout tone="warn" icon={warnIcon} title={risksTitle}>
          <ul
            data-slot="risk-accept-dialog-risks"
            className="grid min-w-0 list-disc gap-1 ps-4 [overflow-wrap:anywhere]"
          >
            {shown.map((risk) => (
              <li key={risk} dir="auto">
                {risk}
              </li>
            ))}
          </ul>
        </Callout>
      )}
      <div data-slot="risk-accept-dialog-acknowledge" className="flex min-w-0 items-start gap-2.5">
        <Checkbox
          id={checkId}
          className="mt-0.5"
          checked={accepted}
          disabled={accepting}
          onCheckedChange={(value) => setAccepted(value === true)}
        />
        <label htmlFor={checkId} dir="auto" className="min-w-0 text-sm [overflow-wrap:anywhere]">
          {acknowledgement}
        </label>
      </div>
      <div data-slot="risk-accept-dialog-footer" className="flex min-w-0 flex-wrap items-center justify-end gap-2 pt-1">
        {!accepted && disabledReason && (
          <p id={reasonId} className="me-auto min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">
            {disabledReason}
          </p>
        )}
        <DialogClose asChild>
          <Button disabled={accepting} onClick={onCancel}>
            {cancelLabel}
          </Button>
        </DialogClose>
        <Button
          variant="danger"
          disabled={!accepted}
          loading={accepting}
          aria-describedby={!accepted && disabledReason ? reasonId : undefined}
          onClick={() => {
            if (accepted && !accepting) onAccept()
          }}
        >
          {acceptLabel}
        </Button>
      </div>
    </div>
  )
}

function RiskAcceptDialog({
  open,
  defaultOpen,
  onOpenChange,
  trigger,
  title,
  description,
  risksTitle,
  risks,
  acknowledgement,
  acceptLabel,
  cancelLabel = riskAcceptDialogLabels.cancelLabel,
  disabledReason,
  accepting = false,
  onAccept,
  onCancel,
  ...props
}: RiskAcceptDialogProps) {
  return (
    <Dialog open={open} defaultOpen={defaultOpen} onOpenChange={onOpenChange}>
      {trigger && <DialogTrigger asChild>{trigger}</DialogTrigger>}
      <DialogContent data-slot="risk-accept-dialog" title={title} description={description} {...props}>
        <RiskAcceptBody
          risksTitle={risksTitle}
          risks={risks}
          acknowledgement={acknowledgement}
          acceptLabel={acceptLabel}
          cancelLabel={cancelLabel}
          disabledReason={disabledReason}
          accepting={accepting}
          onAccept={onAccept}
          onCancel={onCancel}
        />
      </DialogContent>
    </Dialog>
  )
}

export { RiskAcceptBody, RiskAcceptDialog }
