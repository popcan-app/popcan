import { Eye, EyeOff } from "lucide-react"
import type { ComponentProps } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { IconButton } from "../button"
import { CopyButton } from "./copy-button"
import { maskValue } from "./text"

export interface CopyFieldLabels {
  copyLabel: string
  copiedLabel: string
  showLabel: string
  hideLabel: string
}

export const copyFieldLabels: CopyFieldLabels = {
  copyLabel: "Copy",
  copiedLabel: "Copied",
  showLabel: "Show",
  hideLabel: "Hide",
}

export interface CopyFieldProps extends Omit<ComponentProps<"div">, "onCopy" | "children"> {
  value: string
  label: string
  onCopy?: (value: string) => void
  copied?: boolean
  masked?: boolean
  revealed?: boolean
  defaultRevealed?: boolean
  onRevealedChange?: (revealed: boolean) => void
  visibleChars?: number
  mono?: boolean
  /** Shows the whole value on as many lines as it takes, for a command, an address or a key that is read. */
  wrap?: boolean
  disabled?: boolean
  copyLabel?: string
  copiedLabel?: string
  showLabel?: string
  hideLabel?: string
}

function CopyField({
  value,
  label,
  onCopy,
  copied = false,
  masked = false,
  revealed,
  defaultRevealed = false,
  onRevealedChange,
  visibleChars = 0,
  mono = true,
  wrap = false,
  disabled = false,
  copyLabel = copyFieldLabels.copyLabel,
  copiedLabel = copyFieldLabels.copiedLabel,
  showLabel = copyFieldLabels.showLabel,
  hideLabel = copyFieldLabels.hideLabel,
  className,
  ...props
}: CopyFieldProps) {
  const [open, setOpen] = useControllable(revealed, defaultRevealed, onRevealedChange)
  const hidden = masked && !open
  const shown = hidden ? maskValue(value, { visible: visibleChars }) : value
  const size = wrap ? "lg" : "sm"
  return (
    <div
      data-slot="copy-field"
      data-state={hidden ? "masked" : "shown"}
      data-wrap={wrap || undefined}
      role={wrap ? "group" : undefined}
      aria-label={wrap ? label : undefined}
      data-disabled={disabled || undefined}
      className={cn(
        "flex w-full min-w-0 items-center gap-0.5 bg-surface-2 text-sm",
        wrap
          ? "min-h-11 rounded-xl py-1 pe-1"
          : "min-h-7 rounded-md pe-0.5 inset-ring inset-ring-input focus-within:inset-ring-ring",
        disabled && "opacity-45",
        className,
      )}
      {...props}
    >
      {wrap ? (
        <span
          data-slot="copy-field-value"
          dir={mono ? "ltr" : "auto"}
          className={cn(
            "min-w-0 flex-1 px-3 py-1.5 text-start select-text [overflow-wrap:anywhere]",
            mono && "font-mono",
            hidden && "tracking-widest",
          )}
        >
          {shown}
        </span>
      ) : (
        <input
          data-slot="copy-field-value"
          readOnly
          aria-label={label}
          value={shown}
          disabled={disabled}
          dir="auto"
          title={hidden ? undefined : value}
          className={cn(
            "min-h-7 min-w-0 flex-1 truncate bg-transparent px-2.5 outline-hidden",
            mono && "font-mono text-xs",
            hidden && "tracking-widest",
          )}
        />
      )}
      {masked && (
        <IconButton size={size} label={open ? hideLabel : showLabel} disabled={disabled} onClick={() => setOpen(!open)}>
          {open ? <EyeOff aria-hidden /> : <Eye aria-hidden />}
        </IconButton>
      )}
      {onCopy && (
        <CopyButton
          size={size}
          copied={copied}
          copyLabel={copyLabel}
          copiedLabel={copiedLabel}
          disabled={disabled}
          onClick={() => onCopy(value)}
        />
      )}
    </div>
  )
}

export { CopyField }
