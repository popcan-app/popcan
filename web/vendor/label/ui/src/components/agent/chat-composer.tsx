import { Paperclip, SendHorizontal, Square } from "lucide-react"
import { useId, type ComponentProps, type FormEvent, type KeyboardEvent, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Button, IconButton } from "../button"
import { Textarea } from "../textarea"

export interface ChatComposerLabels {
  label: string
  sendLabel: string
  stopLabel: string
  attachLabel: string
}

export const chatComposerLabels: ChatComposerLabels = {
  label: "Message",
  sendLabel: "Send",
  stopLabel: "Stop",
  attachLabel: "Attach a file",
}

export interface ChatComposerProps extends Omit<ComponentProps<"form">, "onSubmit" | "children"> {
  value?: string
  defaultValue?: string
  onValueChange?: (value: string) => void
  onSend: (text: string) => void
  onStop?: () => void
  onAttach?: () => void
  running?: boolean
  stopping?: boolean
  busyReason?: ReactNode
  disabled?: boolean
  label?: string
  placeholder?: string
  sendLabel?: string
  stopLabel?: string
  attachLabel?: string
  context?: ReactNode
  meta?: ReactNode
  maxLength?: number
  clearOnSend?: boolean
}

export function canSend(text: string, options: { running?: boolean; busy?: boolean; disabled?: boolean }): boolean {
  return text.trim().length > 0 && !options.running && !options.busy && !options.disabled
}

function ChatComposer({
  value: valueProp,
  defaultValue = "",
  onValueChange,
  onSend,
  onStop,
  onAttach,
  running = false,
  stopping = false,
  busyReason,
  disabled = false,
  label = chatComposerLabels.label,
  placeholder,
  sendLabel = chatComposerLabels.sendLabel,
  stopLabel = chatComposerLabels.stopLabel,
  attachLabel = chatComposerLabels.attachLabel,
  context,
  meta,
  maxLength = 20_000,
  clearOnSend = true,
  className,
  ...props
}: ChatComposerProps) {
  const [value, setValue] = useControllable(valueProp, defaultValue, onValueChange)
  const reasonId = useId()
  const busy = busyReason !== undefined && busyReason !== null && busyReason !== false && busyReason !== ""
  const ready = canSend(value, { running, busy, disabled })

  const send = () => {
    if (!ready) return
    onSend(value.trim())
    if (clearOnSend) setValue("")
  }
  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    send()
  }
  const handleKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key !== "Enter" || event.shiftKey || event.nativeEvent.isComposing) return
    event.preventDefault()
    send()
  }

  return (
    <form
      data-slot="chat-composer"
      data-state={running ? "running" : busy ? "busy" : "idle"}
      onSubmit={handleSubmit}
      className={cn(
        "squircle grid min-w-0 gap-1 rounded-xl bg-surface px-2 pt-1.5 pb-2 inset-ring inset-ring-border",
        disabled && "opacity-45",
        className,
      )}
      {...props}
    >
      <Textarea
        data-slot="chat-composer-input"
        aria-label={label}
        aria-describedby={busy ? reasonId : undefined}
        placeholder={placeholder}
        value={value}
        maxLength={maxLength}
        disabled={disabled}
        rows={2}
        onChange={(event) => setValue(event.target.value)}
        onKeyDown={handleKeyDown}
        className="max-h-48 resize-none focus:inset-ring-transparent disabled:opacity-100"
      />
      {busy && (
        <p
          id={reasonId}
          data-slot="chat-composer-reason"
          role="status"
          dir="auto"
          className="min-w-0 px-2 text-xs text-warn [overflow-wrap:anywhere]"
        >
          {busyReason}
        </p>
      )}
      <div data-slot="chat-composer-actions" className="flex min-w-0 flex-wrap items-center gap-1">
        {context && <div className="flex max-w-full min-w-0 flex-wrap items-center gap-1">{context}</div>}
        {onAttach && (
          <IconButton label={attachLabel} size="sm" disabled={disabled} onClick={onAttach}>
            <Paperclip aria-hidden />
          </IconButton>
        )}
        <span className="min-w-0 flex-1" />
        {meta && (
          <span data-slot="chat-composer-meta" className="min-w-0 truncate text-2xs text-muted-foreground tabular-nums">
            {meta}
          </span>
        )}
        {running && onStop ? (
          <Button data-slot="chat-composer-stop" variant="danger-ghost" loading={stopping} onClick={onStop}>
            {!stopping && <Square aria-hidden className="fill-current" />}
            <span className="truncate">{stopLabel}</span>
          </Button>
        ) : (
          <Button
            data-slot="chat-composer-send"
            type="submit"
            variant="agent"
            disabled={!ready}
            aria-describedby={busy ? reasonId : undefined}
          >
            <SendHorizontal aria-hidden className="rtl:-scale-x-100" />
            <span className="truncate">{sendLabel}</span>
          </Button>
        )}
      </div>
    </form>
  )
}

export { ChatComposer }
