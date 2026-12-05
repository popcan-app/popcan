import { useEffect, useId, useRef, type ComponentProps, type KeyboardEvent, type ReactNode } from "react"
import { useControllable } from "../lib/use-controllable"
import { cn } from "../lib/utils"
import { Button, IconButton } from "./button"

export interface InlineConfirmProps extends Omit<ComponentProps<"span">, "children"> {
  label: string
  question: ReactNode
  confirmLabel: string
  cancelLabel?: string
  onConfirm: () => void
  onCancel?: () => void
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  confirming?: boolean
  disabled?: boolean
  icon?: ReactNode
  tone?: "danger" | "primary"
  triggerDescribedBy?: string
}

export interface InlineConfirmLabels {
  cancelLabel: string
}

export const inlineConfirmLabels: InlineConfirmLabels = {
  cancelLabel: "Cancel",
}

function InlineConfirm({
  label,
  question,
  confirmLabel,
  cancelLabel = inlineConfirmLabels.cancelLabel,
  onConfirm,
  onCancel,
  open: openProp,
  defaultOpen = false,
  onOpenChange,
  confirming = false,
  disabled = false,
  icon,
  tone = "danger",
  className,
  onKeyDown,
  triggerDescribedBy,
  ...props
}: InlineConfirmProps) {
  const [open, setOpen] = useControllable(openProp, defaultOpen, onOpenChange)
  const showing = open || confirming
  const questionId = useId()
  const triggerRef = useRef<HTMLButtonElement>(null)
  const confirmRef = useRef<HTMLButtonElement>(null)
  const pendingFocus = useRef<"confirm" | "trigger" | null>(null)

  useEffect(() => {
    const target = pendingFocus.current
    if (target === "confirm" && showing) {
      confirmRef.current?.focus()
      pendingFocus.current = null
    } else if (target === "trigger" && !showing) {
      triggerRef.current?.focus()
      pendingFocus.current = null
    }
  }, [showing])

  const ask = () => {
    pendingFocus.current = "confirm"
    setOpen(true)
  }
  const cancel = () => {
    if (confirming) return
    pendingFocus.current = "trigger"
    setOpen(false)
    onCancel?.()
  }
  const confirm = () => {
    pendingFocus.current = "trigger"
    onConfirm()
    setOpen(false)
  }
  const handleKeyDown = (event: KeyboardEvent<HTMLSpanElement>) => {
    onKeyDown?.(event)
    if (event.defaultPrevented || event.key !== "Escape" || !showing) return
    event.preventDefault()
    event.stopPropagation()
    cancel()
  }

  return (
    <span
      data-slot="inline-confirm"
      data-state={showing ? "open" : "closed"}
      className={cn("inline-flex max-w-full min-w-0 flex-wrap items-center gap-1", className)}
      onKeyDown={handleKeyDown}
      {...props}
    >
      {showing ? (
        <span
          data-slot="inline-confirm-pair"
          role="group"
          aria-labelledby={questionId}
          className="inline-flex max-w-full min-w-0 flex-wrap items-center gap-1 animate-fade-in"
        >
          <span
            id={questionId}
            data-slot="inline-confirm-question"
            dir="auto"
            className={cn(
              "min-w-0 me-1 text-xs [overflow-wrap:anywhere]",
              tone === "danger" ? "text-danger" : "text-foreground",
            )}
          >
            {question}
          </span>
          <Button
            ref={confirmRef}
            data-slot="inline-confirm-confirm"
            size="sm"
            variant={tone}
            loading={confirming}
            disabled={disabled}
            aria-describedby={questionId}
            onClick={confirm}
          >
            {confirmLabel}
          </Button>
          <Button data-slot="inline-confirm-cancel" size="sm" disabled={confirming} onClick={cancel}>
            {cancelLabel}
          </Button>
        </span>
      ) : icon ? (
        <IconButton
          ref={triggerRef}
          data-slot="inline-confirm-trigger"
          label={label}
          size="sm"
          variant="quiet"
          disabled={disabled}
          aria-describedby={triggerDescribedBy}
          onClick={ask}
        >
          {icon}
        </IconButton>
      ) : (
        <Button
          ref={triggerRef}
          data-slot="inline-confirm-trigger"
          size="sm"
          variant={tone === "danger" ? "danger-ghost" : "ghost"}
          disabled={disabled}
          aria-describedby={triggerDescribedBy}
          onClick={ask}
        >
          {label}
        </Button>
      )}
    </span>
  )
}

export { InlineConfirm }
