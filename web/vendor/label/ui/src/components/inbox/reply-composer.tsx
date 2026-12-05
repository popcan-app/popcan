import { Bot, CircleAlert, SendHorizontal } from "lucide-react"
import { useId, type ComponentProps, type FormEvent, type KeyboardEvent, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Button, IconButton } from "../button"
import { Textarea } from "../textarea"

export type ReplyComposerVariant = "card" | "inline"

export interface ReplyComposerLabels {
  sendLabel: string
  assistLabel: string
}

export const replyComposerLabels: ReplyComposerLabels = {
  sendLabel: "Send",
  assistLabel: "Draft with the agent",
}

export interface ReplyComposerProps extends Omit<ComponentProps<"form">, "onSubmit" | "children"> {
  label: string
  value?: string
  defaultValue?: string
  onValueChange?: (value: string) => void
  onSend: (text: string) => void
  placeholder?: string
  sendLabel?: string
  sending?: boolean
  disabled?: boolean
  disabledReason?: ReactNode
  error?: ReactNode
  note?: ReactNode
  maxLength?: number
  variant?: ReplyComposerVariant
  from?: ReactNode
  onAssist?: () => void
  assistLabel?: string
  assistIcon?: ReactNode
}

function sendOnEnter(event: KeyboardEvent<HTMLTextAreaElement>) {
  if (event.key !== "Enter" || event.shiftKey || event.nativeEvent.isComposing) return
  event.preventDefault()
  event.currentTarget.form?.requestSubmit()
}

function ReplyComposer({
  label,
  value,
  defaultValue = "",
  onValueChange,
  onSend,
  placeholder,
  sendLabel = replyComposerLabels.sendLabel,
  sending = false,
  disabled = false,
  disabledReason,
  error,
  note,
  maxLength = 2000,
  variant = "card",
  from,
  onAssist,
  assistLabel = replyComposerLabels.assistLabel,
  assistIcon,
  className,
  ...props
}: ReplyComposerProps) {
  const base = useId()
  const ids = {
    input: `${base}-input`,
    note: `${base}-note`,
    error: `${base}-error`,
    reason: `${base}-reason`,
    from: `${base}-from`,
  }
  const [text, setText] = useControllable(value, defaultValue, onValueChange)
  const trimmed = text.trim()
  const hasError = error !== undefined && error !== null && error !== false && error !== ""
  const showReason = disabled && Boolean(disabledReason)
  const describedBy =
    [from ? ids.from : null, note ? ids.note : null, hasError ? ids.error : null, showReason ? ids.reason : null]
      .filter(Boolean)
      .join(" ") || undefined
  const blocked = disabled || sending

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (blocked || trimmed === "") return
    onSend(trimmed)
  }

  const messages = (
    <>
      <div aria-live="polite" className="empty:hidden">
        {hasError && (
          <p
            id={ids.error}
            data-slot="reply-composer-error"
            className="flex min-w-0 items-start gap-1 text-xs text-danger [overflow-wrap:anywhere]"
          >
            <CircleAlert aria-hidden className="mt-px size-3.5 shrink-0" />
            <span className="min-w-0">{error}</span>
          </p>
        )}
      </div>
      {showReason && (
        <p
          id={ids.reason}
          data-slot="reply-composer-reason"
          className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]"
        >
          {disabledReason}
        </p>
      )}
      {note && (
        <p
          id={ids.note}
          data-slot="reply-composer-note"
          className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]"
        >
          {note}
        </p>
      )}
    </>
  )

  if (variant === "inline") {
    return (
      <form
        data-slot="reply-composer"
        data-variant="inline"
        data-disabled={disabled || undefined}
        aria-busy={sending || undefined}
        onSubmit={submit}
        className={cn("grid min-w-0 gap-1.5 border-t border-border px-3 py-2.5", className)}
        {...props}
      >
        <div data-slot="reply-composer-field" className="flex min-w-0 flex-wrap items-end gap-1.5">
          {from && (
            <p
              id={ids.from}
              data-slot="reply-composer-from"
              className="min-w-0 basis-full truncate text-label text-muted-foreground"
              dir="auto"
              title={typeof from === "string" ? from : undefined}
            >
              {from}
            </p>
          )}
          <Textarea
            id={ids.input}
            data-slot="reply-composer-input"
            aria-label={label}
            aria-describedby={describedBy}
            aria-invalid={hasError || undefined}
            rows={1}
            value={text}
            maxLength={maxLength}
            placeholder={placeholder}
            disabled={disabled}
            onChange={(event) => setText(event.target.value)}
            onKeyDown={sendOnEnter}
            className="max-h-40 min-h-8.5 w-auto min-w-40 flex-1 basis-40 resize-none rounded-md-plus py-1.5"
          />
          {onAssist && (
            <IconButton
              data-slot="reply-composer-assist"
              label={assistLabel}
              disabled={blocked}
              onClick={onAssist}
              className="text-agent"
            >
              {assistIcon ?? <Bot aria-hidden />}
            </IconButton>
          )}
          <Button
            type="submit"
            data-slot="reply-composer-send"
            variant="primary"
            size="sm"
            loading={sending}
            disabled={disabled || trimmed === ""}
            className="squircle max-w-full"
          >
            {!sending && <SendHorizontal aria-hidden className="rtl:-scale-x-100" />}
            <span className="truncate">{sendLabel}</span>
          </Button>
        </div>
        {messages}
      </form>
    )
  }

  return (
    <form
      data-slot="reply-composer"
      data-variant="card"
      data-disabled={disabled || undefined}
      aria-busy={sending || undefined}
      onSubmit={submit}
      className={cn("grid min-w-0 gap-1.5", className)}
      {...props}
    >
      <div
        data-slot="reply-composer-field"
        className={cn(
          "squircle flex min-w-0 items-stretch gap-1.5 rounded-xl bg-surface p-1 inset-ring inset-ring-border",
          hasError && "inset-ring-danger",
          disabled && "bg-muted",
        )}
      >
        <input
          id={ids.input}
          data-slot="reply-composer-input"
          aria-label={label}
          aria-describedby={describedBy}
          aria-invalid={hasError || undefined}
          dir="auto"
          value={text}
          maxLength={maxLength}
          placeholder={placeholder}
          disabled={disabled}
          onChange={(event) => setText(event.target.value)}
          className="min-h-8 min-w-0 flex-1 rounded-md-plus bg-hover px-2.5 text-sm transition-[background-color,box-shadow] duration-150 outline-none placeholder:text-muted-foreground/75 not-disabled:hover:bg-selected focus:bg-surface! focus:ring-3 focus:ring-primary-soft disabled:bg-transparent disabled:text-muted-foreground aria-invalid:focus:ring-danger-soft"
        />
        <Button
          type="submit"
          data-slot="reply-composer-send"
          variant="primary"
          size="md"
          loading={sending}
          disabled={disabled || trimmed === ""}
        >
          {!sending && <SendHorizontal aria-hidden className="rtl:-scale-x-100" />}
          <span className="truncate">{sendLabel}</span>
        </Button>
      </div>
      {from && (
        <p
          id={ids.from}
          data-slot="reply-composer-from"
          className="min-w-0 text-label text-muted-foreground"
          dir="auto"
        >
          {from}
        </p>
      )}
      {messages}
    </form>
  )
}

export { ReplyComposer }
