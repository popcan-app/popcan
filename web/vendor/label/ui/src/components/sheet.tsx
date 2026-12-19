import { X } from "lucide-react"
import { Dialog as DialogPrimitive } from "radix-ui"
import type { ComponentProps, ReactNode } from "react"
import { dialogActions, dialogTitle, scrim } from "../lib/overlay"
import { useReturnFocus } from "../lib/return-focus"
import { cn } from "../lib/utils"
import { IconButton } from "./button"

const Sheet = DialogPrimitive.Root

function SheetTrigger(props: ComponentProps<typeof DialogPrimitive.Trigger>) {
  return <DialogPrimitive.Trigger data-slot="sheet-trigger" {...props} />
}

function SheetClose(props: ComponentProps<typeof DialogPrimitive.Close>) {
  return <DialogPrimitive.Close data-slot="sheet-close" {...props} />
}

const sheetBox =
  "fixed z-50 flex min-w-0 flex-col overflow-hidden bg-popover/96 text-popover-foreground shadow-dialog backdrop-blur-glass backdrop-saturate-150 outline-hidden [&_[data-variant=secondary]]:bg-hover [&_[data-variant=secondary]]:shadow-none animate-dialog-in data-[state=closed]:animate-dialog-out [--pop-scale:1]"

export const sheetSides = {
  bottom: "inset-x-0 bottom-0 max-h-[90dvh] w-full rounded-t-3xl pb-[env(safe-area-inset-bottom)] [--pop-y:100%]",
  end: "inset-y-2 end-2 w-[calc(100%-1rem)] max-w-md rounded-3xl squircle-strong [--pop-x:calc(100%+0.5rem)] rtl:[--pop-x:calc(-100%-0.5rem)]",
} as const

export type SheetSide = keyof typeof sheetSides

export interface SheetContentProps extends Omit<ComponentProps<typeof DialogPrimitive.Content>, "title"> {
  title: ReactNode
  description?: ReactNode
  footer?: ReactNode
  side?: SheetSide
  closeLabel?: string
  hideClose?: boolean
}

export interface SheetContentLabels {
  closeLabel: string
}

export const sheetContentLabels: SheetContentLabels = {
  closeLabel: "Close",
}

function SheetContent({
  title,
  description,
  footer,
  side = "end",
  closeLabel = sheetContentLabels.closeLabel,
  hideClose = false,
  className,
  children,
  onOpenAutoFocus,
  onCloseAutoFocus,
  ...props
}: SheetContentProps) {
  const returnFocus = useReturnFocus({ onOpenAutoFocus, onCloseAutoFocus })
  return (
    <DialogPrimitive.Portal>
      <DialogPrimitive.Overlay data-slot="sheet-overlay" className={scrim} />
      <DialogPrimitive.Content
        data-slot="sheet"
        data-side={side}
        {...(description ? {} : { "aria-describedby": undefined })}
        className={cn(sheetBox, sheetSides[side], className)}
        {...returnFocus}
        {...props}
      >
        {side === "bottom" && (
          <div data-slot="sheet-handle" aria-hidden className="mx-auto mt-2 h-1 w-9 shrink-0 rounded-full bg-border" />
        )}
        <div data-slot="sheet-header" className="flex min-w-0 items-start gap-3 px-5 pt-5 last:pb-5">
          <div data-slot="sheet-heading" className="grid min-w-0 flex-1 gap-2 [overflow-wrap:anywhere]">
            <DialogPrimitive.Title data-slot="sheet-title" dir="auto" className={dialogTitle}>
              {title}
            </DialogPrimitive.Title>
            {description && (
              <DialogPrimitive.Description
                data-slot="sheet-description"
                dir="auto"
                className="text-sm text-muted-foreground"
              >
                {description}
              </DialogPrimitive.Description>
            )}
          </div>
          {!hideClose && (
            <DialogPrimitive.Close asChild>
              <IconButton data-slot="sheet-close" label={closeLabel} size="sm" className="-me-1.5">
                <X aria-hidden />
              </IconButton>
            </DialogPrimitive.Close>
          )}
        </div>
        {children && (
          <div
            data-slot="sheet-body"
            className="min-h-0 min-w-0 flex-1 overflow-y-auto px-5 pt-2 pb-1 text-sm last:pb-5"
          >
            {children}
          </div>
        )}
        {footer && (
          <div
            data-slot="sheet-footer"
            className={cn(dialogActions, "mt-auto px-5 pt-3.5 pb-5 [[data-slot=sheet-header]+&]:pt-4.5")}
          >
            {footer}
          </div>
        )}
      </DialogPrimitive.Content>
    </DialogPrimitive.Portal>
  )
}

export { Sheet, SheetClose, SheetContent, SheetTrigger }
