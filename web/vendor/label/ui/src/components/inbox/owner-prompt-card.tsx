import { Clock, MessageCircleQuestion } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { countdown, displayText } from "./inbox-format"
import { OptionPrompt, type PromptAnswer, type PromptOption } from "./option-prompt"
import { ReplyComposer } from "./reply-composer"

export type OwnerPromptVariant = "choose" | "confirm" | "input"

export interface OwnerPromptCardLabels {
  expiresLabel: (remaining: string) => string
  expiredLabel: string
  expiredReason: string
  submitLabel: string
  confirmLabel: string
  cancelLabel: string
  inputLabel: string
}

export const ownerPromptCardLabels: OwnerPromptCardLabels = {
  expiresLabel: (remaining) => `Expires in ${remaining}`,
  expiredLabel: "Expired",
  expiredReason: "This question expired before anyone answered.",
  submitLabel: "Send answer",
  confirmLabel: "Confirm",
  cancelLabel: "Cancel",
  inputLabel: "Answer",
}

export interface OwnerPromptCardProps extends Omit<ComponentProps<"section">, "title" | "onSubmit"> {
  variant: OwnerPromptVariant
  title: string
  description?: string
  requester: string
  device?: string
  expiresAt?: number
  now?: number
  expiresLabel?: (remaining: string) => string
  expiredLabel?: string
  expiredReason?: ReactNode
  options?: readonly PromptOption[]
  allowCustom?: boolean
  customLabel?: string
  onChoose?: (answer: PromptAnswer) => void
  submitLabel?: string
  onConfirm?: () => void
  onCancel?: () => void
  confirmLabel?: string
  cancelLabel?: string
  inputLabel?: string
  placeholder?: string
  onSubmitText?: (text: string) => void
  pending?: boolean
  error?: ReactNode
}

const noOptions: readonly PromptOption[] = []

function OwnerPromptCard({
  variant,
  title,
  description,
  requester,
  device,
  expiresAt,
  now,
  expiresLabel = ownerPromptCardLabels.expiresLabel,
  expiredLabel = ownerPromptCardLabels.expiredLabel,
  expiredReason = ownerPromptCardLabels.expiredReason,
  options = noOptions,
  allowCustom = false,
  customLabel,
  onChoose,
  submitLabel = ownerPromptCardLabels.submitLabel,
  onConfirm,
  onCancel,
  confirmLabel = ownerPromptCardLabels.confirmLabel,
  cancelLabel = ownerPromptCardLabels.cancelLabel,
  inputLabel = ownerPromptCardLabels.inputLabel,
  placeholder,
  onSubmitText,
  pending = false,
  error,
  className,
  ...props
}: OwnerPromptCardProps) {
  const base = useId()
  const ids = { title: `${base}-title`, reason: `${base}-reason` }
  const timer = expiresAt === undefined || now === undefined ? null : countdown(expiresAt, now)
  const expired = timer?.expired ?? false
  const safeTitle = displayText(title, 300).text
  const safeDescription = description === undefined ? "" : displayText(description).text
  const meta = [requester, device ?? ""]
    .filter((part) => part !== "")
    .map((part) => displayText(part, 120).text)
    .join(" · ")

  return (
    <section
      data-slot="owner-prompt-card"
      data-variant={variant}
      data-state={expired ? "expired" : "open"}
      aria-labelledby={ids.title}
      className={cn(
        "grid min-w-0 gap-2.5 rounded-xl bg-surface p-3 text-foreground shadow-card inset-ring inset-ring-border",
        className,
      )}
      {...props}
    >
      <div data-slot="owner-prompt-card-header" className="flex min-w-0 items-start gap-2.5">
        <span
          data-slot="owner-prompt-card-icon"
          aria-hidden
          className={cn(
            "grid size-8 shrink-0 place-items-center rounded-lg [&_svg]:size-4",
            expired ? "bg-muted text-muted-foreground" : "bg-agent-soft text-agent",
          )}
        >
          <MessageCircleQuestion className="rtl:-scale-x-100" />
        </span>
        <div className="grid min-w-0 flex-1 gap-0.5">
          <h3 id={ids.title} className="min-w-0 text-sm font-semibold [overflow-wrap:anywhere]" dir="auto">
            {safeTitle}
          </h3>
          <p
            data-slot="owner-prompt-card-requester"
            className="min-w-0 truncate text-xs text-muted-foreground"
            title={meta}
            dir="auto"
          >
            {meta}
          </p>
        </div>
        {timer && (
          <span
            data-slot="owner-prompt-card-expiry"
            role="timer"
            className={cn(
              "flex max-w-[50%] min-w-0 shrink-0 items-center gap-1 text-xs text-muted-foreground tabular-nums",
              expired && "text-danger",
            )}
          >
            <Clock aria-hidden className="size-3.5 shrink-0" />
            <span className="min-w-0 truncate">{expired ? expiredLabel : expiresLabel(timer.text)}</span>
          </span>
        )}
      </div>
      {safeDescription && (
        <p
          data-slot="owner-prompt-card-description"
          className="min-w-0 text-sm whitespace-pre-line [overflow-wrap:anywhere]"
          dir="auto"
        >
          {safeDescription}
        </p>
      )}
      {variant === "choose" && (
        <OptionPrompt
          label={safeTitle}
          options={options}
          allowCustom={allowCustom}
          customLabel={customLabel}
          onSubmit={(answer) => onChoose?.(answer)}
          submitLabel={submitLabel}
          submitting={pending}
          disabled={expired}
          disabledReason={expired ? expiredReason : undefined}
          error={error}
        />
      )}
      {variant === "input" && (
        <ReplyComposer
          label={inputLabel}
          placeholder={placeholder}
          sendLabel={submitLabel}
          onSend={(text) => onSubmitText?.(text)}
          sending={pending}
          disabled={expired}
          disabledReason={expired ? expiredReason : undefined}
          error={error}
        />
      )}
      {variant === "confirm" && (
        <div data-slot="owner-prompt-card-actions" className="grid min-w-0 gap-1.5">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            <Button
              data-slot="owner-prompt-card-confirm"
              variant="agent"
              onClick={onConfirm}
              loading={pending}
              disabled={expired}
              aria-describedby={expired ? ids.reason : undefined}
            >
              {confirmLabel}
            </Button>
            <Button
              data-slot="owner-prompt-card-cancel"
              variant="ghost"
              onClick={onCancel}
              disabled={expired || pending}
              aria-describedby={expired ? ids.reason : undefined}
            >
              {cancelLabel}
            </Button>
          </div>
          {error !== undefined && error !== null && error !== false && error !== "" && (
            <p
              data-slot="owner-prompt-card-error"
              role="alert"
              className="min-w-0 text-xs text-danger [overflow-wrap:anywhere]"
            >
              {error}
            </p>
          )}
          {expired && (
            <p
              id={ids.reason}
              data-slot="owner-prompt-card-reason"
              role="status"
              className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]"
            >
              {expiredReason}
            </p>
          )}
        </div>
      )}
    </section>
  )
}

export { OwnerPromptCard }
