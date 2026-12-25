import { AlertDialog, AlertDialogContent } from "@popcan/ui"
import { useRef, type ReactNode, type RefObject } from "react"
import { kitProps } from "../i18n/kit.gen"

/** A question before a step that ends something. The focus returns to what opened it, or to the fallback when that is gone. */
export function ConfirmDialog({
  open,
  title,
  description,
  confirmLabel,
  cancelLabel = kitProps.alertDialogContent.cancelLabel,
  busy = false,
  fallback,
  onConfirm,
  onClose,
  children,
}: {
  open: boolean
  title: string
  description: string
  confirmLabel: string
  cancelLabel?: string
  busy?: boolean
  fallback: RefObject<HTMLElement | null>
  onConfirm: () => void
  onClose: () => void
  children?: ReactNode
}) {
  const opener = useRef<Element>(null)
  return (
    <AlertDialog open={open} onOpenChange={(next) => !next && !busy && onClose()}>
      <AlertDialogContent
        className="max-md:[&_[data-slot=button]]:min-h-11!"
        title={title}
        description={description}
        cancelLabel={cancelLabel}
        confirmLabel={confirmLabel}
        confirming={busy}
        onOpenAutoFocus={() => {
          opener.current = document.activeElement
        }}
        onCloseAutoFocus={(e) => {
          e.preventDefault()
          const back = opener.current
          const to = back instanceof HTMLElement && back !== document.body && back.isConnected ? back : fallback.current
          to?.focus({ preventScroll: true })
        }}
        onConfirm={(e) => {
          e.preventDefault()
          onConfirm()
        }}
      >
        {children}
      </AlertDialogContent>
    </AlertDialog>
  )
}
