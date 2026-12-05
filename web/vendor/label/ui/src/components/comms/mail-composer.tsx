import { Paperclip, Send, X } from "lucide-react"
import { useState, type ComponentProps, type FormEvent, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Button, IconButton } from "../button"
import { Field } from "../field"
import { Input } from "../input"
import { Textarea } from "../textarea"
import { formatBytes } from "../data-display/files"
import { parseRecipients, previewText } from "./comms-format"
import type { MailAttachment } from "./message-view"

export interface MailDraft {
  to: string
  cc: string
  subject: string
  body: string
}

const noAttachments: readonly MailAttachment[] = []

const emptyDraft: MailDraft = { to: "", cc: "", subject: "", body: "" }

export interface MailComposerProps extends Omit<
  ComponentProps<"form">,
  "onChange" | "onSubmit" | "children" | "defaultValue"
> {
  value?: MailDraft
  defaultValue?: MailDraft
  onValueChange?: (draft: MailDraft) => void
  onSend: (draft: MailDraft) => void
  onDiscard?: () => void
  from?: ReactNode
  variant?: "full" | "reply"
  showCc?: boolean
  attachments?: readonly MailAttachment[]
  onAttach?: () => void
  onRemoveAttachment?: (id: string) => void
  extraActions?: ReactNode
  sending?: boolean
  error?: ReactNode
  disabled?: boolean
  maxRecipients?: number
  maxBodyLength?: number
  fromLabel?: string
  toLabel?: string
  ccLabel?: string
  subjectLabel?: string
  bodyLabel?: string
  sendLabel?: string
  discardLabel?: string
  attachLabel?: string
  removeAttachmentLabel?: (name: string) => string
  recipientsRequiredText?: string
  invalidRecipientsText?: (invalid: readonly string[]) => string
  tooManyRecipientsText?: string
}

export interface MailComposerLabels {
  fromLabel: string
  toLabel: string
  ccLabel: string
  subjectLabel: string
  bodyLabel: string
  sendLabel: string
  discardLabel: string
  attachLabel: string
  removeAttachmentLabel: (name: string) => string
  recipientsRequiredText: string
  invalidRecipientsText: (invalid: readonly string[]) => string
  tooManyRecipientsText: string
}

export const mailComposerLabels: MailComposerLabels = {
  fromLabel: "From",
  toLabel: "To",
  ccLabel: "Cc",
  subjectLabel: "Subject",
  bodyLabel: "Message",
  sendLabel: "Send",
  discardLabel: "Discard",
  attachLabel: "Attach a file",
  removeAttachmentLabel: (name) => `Remove ${name}`,
  recipientsRequiredText: "Add at least one recipient.",
  invalidRecipientsText: (invalid) => `Not an email address: ${invalid.join(", ")}`,
  tooManyRecipientsText: "Too many recipients.",
}

export function recipientError(
  text: string,
  required: boolean,
  max: number,
  messages: { required: string; invalid: (invalid: readonly string[]) => string; tooMany: string },
): string | undefined {
  const parsed = parseRecipients(text, max)
  if (parsed.overflow) return messages.tooMany
  if (parsed.invalid.length > 0) return messages.invalid(parsed.invalid.slice(0, 3))
  if (required && parsed.valid.length === 0) return messages.required
  return undefined
}

function MailComposer({
  value,
  defaultValue = emptyDraft,
  onValueChange,
  onSend,
  onDiscard,
  from,
  variant = "full",
  showCc = false,
  attachments = noAttachments,
  onAttach,
  onRemoveAttachment,
  extraActions,
  sending = false,
  error,
  disabled = false,
  maxRecipients = 50,
  maxBodyLength = 100_000,
  fromLabel = mailComposerLabels.fromLabel,
  toLabel = mailComposerLabels.toLabel,
  ccLabel = mailComposerLabels.ccLabel,
  subjectLabel = mailComposerLabels.subjectLabel,
  bodyLabel = mailComposerLabels.bodyLabel,
  sendLabel = mailComposerLabels.sendLabel,
  discardLabel = mailComposerLabels.discardLabel,
  attachLabel = mailComposerLabels.attachLabel,
  removeAttachmentLabel = mailComposerLabels.removeAttachmentLabel,
  recipientsRequiredText = mailComposerLabels.recipientsRequiredText,
  invalidRecipientsText = mailComposerLabels.invalidRecipientsText,
  tooManyRecipientsText = mailComposerLabels.tooManyRecipientsText,
  className,
  ...props
}: MailComposerProps) {
  const [draft, setDraft] = useControllable(value, defaultValue, onValueChange)
  const [attempted, setAttempted] = useState(false)
  const messages = { required: recipientsRequiredText, invalid: invalidRecipientsText, tooMany: tooManyRecipientsText }
  const toError = recipientError(draft.to, true, maxRecipients, messages)
  const ccError = recipientError(draft.cc, false, maxRecipients, messages)
  const locked = disabled || sending
  const update = (patch: Partial<MailDraft>) => setDraft({ ...draft, ...patch })
  const reply = variant === "reply"

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    setAttempted(true)
    if (locked || toError || ccError) return
    onSend(draft)
  }

  return (
    <form
      data-slot="mail-composer"
      noValidate
      aria-busy={sending || undefined}
      onSubmit={submit}
      data-variant={variant}
      className={cn("grid min-w-0", reply ? "gap-2" : "gap-3", className)}
      {...props}
    >
      {from && (
        <div data-slot="mail-composer-from" className="flex min-w-0 items-center gap-1.5 text-xs">
          <span className="shrink-0 text-muted-foreground">{fromLabel}</span>
          <span className="min-w-0 truncate font-mono">{from}</span>
        </div>
      )}
      {!reply && (
        <Field label={toLabel} error={attempted ? toError : undefined} required disabled={locked}>
          <Input
            type="text"
            inputMode="email"
            autoComplete="email"
            value={draft.to}
            onChange={(event) => update({ to: event.target.value })}
          />
        </Field>
      )}
      {showCc && !reply && (
        <Field label={ccLabel} error={attempted ? ccError : undefined} disabled={locked}>
          <Input
            type="text"
            inputMode="email"
            value={draft.cc}
            onChange={(event) => update({ cc: event.target.value })}
          />
        </Field>
      )}
      {!reply && (
        <Field label={subjectLabel} disabled={locked}>
          <Input
            type="text"
            maxLength={998}
            value={draft.subject}
            onChange={(event) => update({ subject: event.target.value })}
          />
        </Field>
      )}
      <Field label={bodyLabel} hideLabel={reply} disabled={locked}>
        <Textarea
          rows={reply ? 4 : 8}
          maxLength={maxBodyLength}
          value={draft.body}
          onChange={(event) => update({ body: event.target.value })}
        />
      </Field>
      {attachments.length > 0 && (
        <ul data-slot="mail-composer-attachments" className="flex min-w-0 flex-wrap gap-1.5">
          {attachments.slice(0, 50).map((file) => {
            const name = previewText(file.name, 255) || file.id
            return (
              <li
                key={file.id}
                className="flex max-w-full min-w-0 items-center gap-1.5 rounded-md bg-surface-2 ps-2 pe-0.5 py-0.5 text-xs"
              >
                <Paperclip aria-hidden className="size-3.5 shrink-0 text-muted-foreground" />
                <span dir="auto" className="min-w-0 truncate" title={name}>
                  {name}
                </span>
                {file.size !== undefined && (
                  <span className="shrink-0 text-2xs text-muted-foreground tabular-nums">{formatBytes(file.size)}</span>
                )}
                {onRemoveAttachment && (
                  <IconButton
                    size="sm"
                    label={removeAttachmentLabel(name)}
                    disabled={locked}
                    onClick={() => onRemoveAttachment(file.id)}
                  >
                    <X aria-hidden />
                  </IconButton>
                )}
              </li>
            )
          })}
        </ul>
      )}
      <div aria-live="polite">
        {(error || (reply && attempted && toError)) && (
          <p data-slot="mail-composer-error" className="min-w-0 text-xs text-danger [overflow-wrap:anywhere]">
            {error || toError}
          </p>
        )}
      </div>
      <div className={cn("flex min-w-0 flex-wrap items-center", reply ? "gap-1.5" : "gap-2")}>
        <Button type="submit" variant="primary" size={reply ? "sm" : "md"} loading={sending} disabled={disabled}>
          {!sending && !reply && <Send aria-hidden />}
          <span className="truncate">{sendLabel}</span>
        </Button>
        {onAttach && (
          <IconButton label={attachLabel} size={reply ? "sm" : "md"} disabled={locked} onClick={onAttach}>
            <Paperclip aria-hidden />
          </IconButton>
        )}
        {extraActions}
        {onDiscard && (
          <Button variant="quiet" size={reply ? "sm" : "md"} className="ms-auto" disabled={sending} onClick={onDiscard}>
            {discardLabel}
          </Button>
        )}
      </div>
    </form>
  )
}

export { MailComposer }
