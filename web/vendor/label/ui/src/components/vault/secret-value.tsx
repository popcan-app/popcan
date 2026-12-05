import { Eye, EyeOff } from "lucide-react"
import type { ComponentProps } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { IconButton } from "../button"
import { CopyButton } from "../data-display/copy-button"
import { clipText, maskText } from "./vault"

const maxShown = 4096

export interface SecretValueLabels {
  hiddenLabel: string
  revealLabel: string
  hideLabel: string
  copyLabel: string
  copiedLabel: string
}

export const secretValueLabels: SecretValueLabels = {
  hiddenLabel: "Hidden",
  revealLabel: "Reveal",
  hideLabel: "Hide",
  copyLabel: "Copy",
  copiedLabel: "Copied",
}

export interface SecretValueProps extends Omit<ComponentProps<"div">, "children" | "onCopy" | "title"> {
  value: string
  label: string
  revealed?: boolean
  defaultRevealed?: boolean
  onRevealedChange?: (revealed: boolean) => void
  revealable?: boolean
  onCopy?: (value: string) => void
  copied?: boolean
  mono?: boolean
  align?: "start" | "end"
  maskLength?: number
  disabled?: boolean
  hiddenLabel?: string
  revealLabel?: string
  hideLabel?: string
  copyLabel?: string
  copiedLabel?: string
}

function SecretValue({
  value,
  label,
  revealed,
  defaultRevealed = false,
  onRevealedChange,
  revealable = true,
  onCopy,
  copied = false,
  mono = true,
  align = "start",
  maskLength = 12,
  disabled = false,
  hiddenLabel = secretValueLabels.hiddenLabel,
  revealLabel = secretValueLabels.revealLabel,
  hideLabel = secretValueLabels.hideLabel,
  copyLabel = secretValueLabels.copyLabel,
  copiedLabel = secretValueLabels.copiedLabel,
  className,
  ...props
}: SecretValueProps) {
  const [open, setOpen] = useControllable(revealed, defaultRevealed, onRevealedChange)
  const shown = open && revealable
  const clipped = shown ? clipText(value, maxShown) : undefined
  return (
    <div
      data-slot="secret-value"
      data-state={shown ? "revealed" : "masked"}
      role="group"
      aria-label={label}
      className={cn("flex min-h-7 w-full min-w-0 items-center gap-1.5 text-sm", className)}
      {...props}
    >
      <span
        data-slot="secret-value-text"
        className={cn(
          "min-w-0 flex-1 truncate py-1",
          mono && "font-mono",
          align === "end" && "text-end",
          disabled && "opacity-45",
        )}
      >
        {clipped ? (
          <span dir="auto" className="select-text">
            {clipped.text}
            {clipped.clipped && <span aria-hidden>…</span>}
          </span>
        ) : (
          <>
            <span aria-hidden className="tracking-widest text-muted-foreground select-none">
              {maskText(maskLength)}
            </span>
            <span className="sr-only">{hiddenLabel}</span>
          </>
        )}
      </span>
      {revealable && (
        <IconButton
          data-slot="secret-value-toggle"
          size="sm"
          label={shown ? hideLabel : revealLabel}
          disabled={disabled}
          onClick={() => setOpen(!open)}
        >
          {shown ? <EyeOff aria-hidden /> : <Eye aria-hidden />}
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

export { SecretValue }
