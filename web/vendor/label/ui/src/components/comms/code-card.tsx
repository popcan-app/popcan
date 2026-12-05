import { KeyRound } from "lucide-react"
import { useMemo, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Callout, type CalloutProps } from "../callout"
import { CopyButton } from "../data-display/copy-button"
import { Progress } from "../meter"
import { formatCountdown } from "./cards-format"
import { previewText } from "./comms-format"

export interface CodeCardProps extends Omit<CalloutProps, "title" | "tone" | "icon" | "titleStyle" | "actions"> {
  code: string
  source: string
  remainingSeconds?: number
  totalSeconds?: number
  expiresLabel?: (countdown: string) => string
  expiredLabel?: string
  codeLabel?: string
  onCopy?: () => void
  copied?: boolean
  copyLabel?: string
  copiedLabel?: string
  note?: ReactNode
  actions?: ReactNode
}

const keyIcon = <KeyRound />

export interface CodeCardLabels {
  expiresLabel: (countdown: string) => string
  expiredLabel: string
  codeLabel: string
  copyLabel: string
  copiedLabel: string
}

export const codeCardLabels: CodeCardLabels = {
  expiresLabel: (countdown) => `Expires in ${countdown}`,
  expiredLabel: "Expired",
  codeLabel: "One-time code",
  copyLabel: "Copy code",
  copiedLabel: "Copied",
}

function CodeCard({
  code,
  source,
  remainingSeconds,
  totalSeconds,
  expiresLabel = codeCardLabels.expiresLabel,
  expiredLabel = codeCardLabels.expiredLabel,
  codeLabel = codeCardLabels.codeLabel,
  onCopy,
  copied = false,
  copyLabel = codeCardLabels.copyLabel,
  copiedLabel = codeCardLabels.copiedLabel,
  note,
  actions,
  className,
  ...props
}: CodeCardProps) {
  const timed = remainingSeconds !== undefined
  const expired = timed && remainingSeconds <= 0
  const shownCode = previewText(code, 32)
  const countdown = timed ? formatCountdown(remainingSeconds) : ""
  const title = useMemo(
    () => (
      <span
        dir="ltr"
        className={cn("block truncate", expired && "text-muted-foreground line-through")}
        title={shownCode}
      >
        {shownCode}
      </span>
    ),
    [expired, shownCode],
  )
  const buttons = useMemo(
    () => (
      <>
        {actions}
        {onCopy && (
          <CopyButton
            copied={copied}
            copyLabel={copyLabel}
            copiedLabel={copiedLabel}
            disabled={expired}
            onClick={onCopy}
          />
        )}
      </>
    ),
    [actions, onCopy, copied, copyLabel, copiedLabel, expired],
  )
  return (
    <Callout
      data-slot="code-card"
      data-expired={expired || undefined}
      tone={expired ? "neutral" : "success"}
      icon={keyIcon}
      titleStyle="code"
      aria-label={codeLabel}
      title={title}
      actions={buttons}
      className={className}
      {...props}
    >
      <span className="grid min-w-0 gap-1">
        <span className="flex min-w-0 flex-wrap items-center gap-x-1.5">
          <span className="min-w-0 truncate" title={source}>
            {source}
          </span>
          {timed && (
            <>
              <span aria-hidden>·</span>
              <span data-slot="code-card-expiry" className={cn("shrink-0 tabular-nums", expired && "text-danger")}>
                {expired ? expiredLabel : expiresLabel(countdown)}
              </span>
            </>
          )}
        </span>
        {timed && !expired && totalSeconds !== undefined && totalSeconds > 0 && (
          <Progress
            value={remainingSeconds}
            max={totalSeconds}
            label={expiresLabel(countdown)}
            tone="ok"
            className="h-1"
          />
        )}
        {note}
      </span>
    </Callout>
  )
}

export { CodeCard }
