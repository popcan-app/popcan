import { AlertDialog as AlertDialogPrimitive } from "radix-ui"
import type { ComponentProps, MouseEvent, ReactNode } from "react"
import { dialogActions, dialogBox, dialogPanel, dialogSizes, dialogTitle, scrim } from "../lib/overlay"
import { cn } from "../lib/utils"
import { Button } from "./button"

const AlertDialog = AlertDialogPrimitive.Root
const AlertDialogTrigger = AlertDialogPrimitive.Trigger

export interface AlertDialogContentProps extends Omit<ComponentProps<typeof AlertDialogPrimitive.Content>, "title"> {
  title: ReactNode
  description: ReactNode
  confirmLabel: string
  cancelLabel?: string
  onConfirm: (event: MouseEvent<HTMLButtonElement>) => void
  tone?: "danger" | "primary"
  confirming?: boolean
}

export interface AlertDialogContentLabels {
  cancelLabel: string
}

export const alertDialogContentLabels: AlertDialogContentLabels = {
  cancelLabel: "Cancel",
}

function AlertDialogContent({
  title,
  description,
  confirmLabel,
  cancelLabel = alertDialogContentLabels.cancelLabel,
  onConfirm,
  tone = "danger",
  confirming = false,
  className,
  children,
  ...props
}: AlertDialogContentProps) {
  return (
    <AlertDialogPrimitive.Portal>
      <AlertDialogPrimitive.Overlay data-slot="alert-dialog-overlay" className={scrim} />
      <AlertDialogPrimitive.Content
        data-slot="alert-dialog"
        className={cn(dialogBox, dialogSizes.md, dialogPanel, "gap-2 p-5", className)}
        {...props}
      >
        <AlertDialogPrimitive.Title dir="auto" className={dialogTitle}>
          {title}
        </AlertDialogPrimitive.Title>
        <AlertDialogPrimitive.Description dir="auto" className="text-sm text-muted-foreground [overflow-wrap:anywhere]">
          {description}
        </AlertDialogPrimitive.Description>
        {children}
        <div data-slot="alert-dialog-footer" className={cn(dialogActions, "mt-2.5")}>
          <AlertDialogPrimitive.Cancel asChild>
            <Button disabled={confirming}>{cancelLabel}</Button>
          </AlertDialogPrimitive.Cancel>
          <AlertDialogPrimitive.Action asChild>
            <Button variant={tone} loading={confirming} onClick={onConfirm}>
              {confirmLabel}
            </Button>
          </AlertDialogPrimitive.Action>
        </div>
      </AlertDialogPrimitive.Content>
    </AlertDialogPrimitive.Portal>
  )
}

export { AlertDialog, AlertDialogContent, AlertDialogTrigger }
