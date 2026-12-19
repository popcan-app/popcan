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
  return (
    <div
      data-slot="copy-field"
      data-state={hidden ? "masked" : "shown"}
      data-disabled={disabled || undefined}
      className={cn(
        "flex min-h-7 w-full min-w-0 items-center gap-0.5 rounded-md bg-surface-2 pe-0.5 text-sm inset-ring inset-ring-input focus-within:inset-ring-ring",
        disabled && "opacity-45",
        className,
      )}
      {...props}
    >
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
      {masked && (
        <IconButton size="sm" label={open ? hideLabel : showLabel} disabled={disabled} onClick={() => setOpen(!open)}>
          {open ? <EyeOff aria-hidden /> : <Eye aria-hidden />}
        </IconButton>
      )}
      {onCopy && (
        <CopyButton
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
