import { X } from "lucide-react"
import { Dialog as DialogPrimitive } from "radix-ui"
import type { ComponentProps, ReactNode } from "react"
import { dialogActions, dialogBox, dialogPanel, dialogSizes, dialogTitle, scrim } from "../lib/overlay"
import { useReturnFocus } from "../lib/return-focus"
import { cn } from "../lib/utils"
import { IconButton } from "./button"

const Dialog = DialogPrimitive.Root
const DialogTrigger = DialogPrimitive.Trigger
const DialogClose = DialogPrimitive.Close

export interface DialogContentProps extends Omit<ComponentProps<typeof DialogPrimitive.Content>, "title"> {
  title: ReactNode
  description?: ReactNode
  footer?: ReactNode
  size?: keyof typeof dialogSizes
  closeLabel?: string
  showClose?: boolean
}

export interface DialogContentLabels {
  closeLabel: string
}

export const dialogContentLabels: DialogContentLabels = {
  closeLabel: "Close",
}

function DialogContent({
  title,
  description,
  footer,
  size = "md",
  closeLabel = dialogContentLabels.closeLabel,
  showClose = false,
  className,
  children,
  onOpenAutoFocus,
  onCloseAutoFocus,
  ...props
}: DialogContentProps) {
  const returnFocus = useReturnFocus({ onOpenAutoFocus, onCloseAutoFocus })
  return (
    <DialogPrimitive.Portal>
      <DialogPrimitive.Overlay data-slot="dialog-overlay" className={scrim} />
      <DialogPrimitive.Content
        data-slot="dialog"
        {...(description ? {} : { "aria-describedby": undefined })}
        className={cn(dialogBox, dialogSizes[size], dialogPanel, className)}
        {...returnFocus}
        {...props}
      >
        <div data-slot="dialog-header" className="flex min-w-0 items-start gap-3 px-5 pt-5 last:pb-5">
          <div className="grid min-w-0 flex-1 gap-2 [overflow-wrap:anywhere]">
            <DialogPrimitive.Title dir="auto" className={dialogTitle}>
              {title}
            </DialogPrimitive.Title>
            {description && (
              <DialogPrimitive.Description dir="auto" className="text-sm text-muted-foreground">
                {description}
              </DialogPrimitive.Description>
            )}
          </div>
          {showClose && (
            <DialogPrimitive.Close asChild>
              <IconButton label={closeLabel} size="sm" className="-me-1.5 -mt-0.5">
                <X aria-hidden />
              </IconButton>
            </DialogPrimitive.Close>
          )}
        </div>
        {children && (
          <div data-slot="dialog-body" className="min-h-0 min-w-0 overflow-y-auto px-5 pt-2 pb-1 text-sm last:pb-5">
            {children}
          </div>
        )}
        {footer && (
          <div
            data-slot="dialog-footer"
            className={cn(dialogActions, "px-5 pt-3.5 pb-5 [[data-slot=dialog-header]+&]:pt-4.5")}
          >
            {footer}
          </div>
        )}
      </DialogPrimitive.Content>
    </DialogPrimitive.Portal>
  )
}

export { Dialog, DialogClose, DialogContent, DialogTrigger }
