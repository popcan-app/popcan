import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { CopyButton } from "../data-display/copy-button"
import { otpCountdown, ringDash, splitOtp } from "./vault"

const radius = 6.5
const lowSeconds = 5

export interface OtpCodeLabels {
  label: string
  copyLabel: string
  copiedLabel: string
  expiredLabel: string
  invalidLabel: string
  secondsLabel: (seconds: number) => string
}

export const otpCodeLabels: OtpCodeLabels = {
  label: "One-time code",
  copyLabel: "Copy code",
  copiedLabel: "Copied",
  expiredLabel: "Expired",
  invalidLabel: "Invalid code",
  secondsLabel: (seconds) => `${seconds} seconds left`,
}

export interface OtpCodeProps extends Omit<ComponentProps<"div">, "children" | "onCopy"> {
  code: string
  now: number
  issuedAt: number
  period?: number
  label?: string
  onCopy?: (code: string) => void
  copied?: boolean
  copyLabel?: string
  copiedLabel?: string
  expiredLabel?: string
  invalidLabel?: string
  secondsLabel?: (seconds: number) => string
}

function OtpCode({
  code,
  now,
  issuedAt,
  period = 30,
  label = otpCodeLabels.label,
  onCopy,
  copied = false,
  copyLabel = otpCodeLabels.copyLabel,
  copiedLabel = otpCodeLabels.copiedLabel,
  expiredLabel = otpCodeLabels.expiredLabel,
  invalidLabel = otpCodeLabels.invalidLabel,
  secondsLabel = otpCodeLabels.secondsLabel,
  className,
  ...props
}: OtpCodeProps) {
  const { groups, valid } = splitOtp(code)
  const countdown = otpCountdown({ period, issuedAt, now })
  const dash = ringDash(countdown.fraction, radius)
  const state = !valid ? "invalid" : countdown.expired ? "expired" : "active"
  const low = state === "active" && countdown.seconds <= lowSeconds
  const digits = groups.join("")
  return (
    <div
      data-slot="otp-code"
      data-state={state}
      role="group"
      aria-label={label}
      className={cn("flex min-h-8 w-full min-w-0 flex-wrap items-center gap-2", className)}
      {...props}
    >
      <svg
        data-slot="otp-code-ring"
        aria-hidden
        viewBox="0 0 18 18"
        strokeWidth={5}
        className="size-4.5 shrink-0 -rotate-90 fill-none"
      >
        <circle cx="9" cy="9" r={radius} className="stroke-muted" />
        {state === "active" && (
          <circle
            cx="9"
            cy="9"
            r={radius}
            strokeDasharray={dash.length}
            strokeDashoffset={dash.offset}
            className={low ? "stroke-warn" : "stroke-ok"}
          />
        )}
      </svg>
      <span
        data-slot="otp-code-digits"
        dir="ltr"
        className={cn(
          "flex min-w-0 gap-1.5 font-mono text-lg leading-tight font-medium tracking-wide tabular-nums",
          state !== "active" && "text-muted-foreground line-through",
        )}
      >
        {groups[0] && <span>{groups[0]}</span>}
        {groups[1] && <span>{groups[1]}</span>}
      </span>
      <span
        data-slot="otp-code-status"
        className={cn("min-w-0 text-sm text-muted-foreground tabular-nums", low && "text-warn")}
      >
        {state === "invalid" ? (
          invalidLabel
        ) : state === "expired" ? (
          expiredLabel
        ) : (
          <>
            <span aria-hidden>{countdown.seconds}s</span>
            <span className="sr-only">{secondsLabel(countdown.seconds)}</span>
          </>
        )}
      </span>
      {onCopy && valid && (
        <CopyButton
          className="ms-auto"
          copied={copied}
          copyLabel={copyLabel}
          copiedLabel={copiedLabel}
          disabled={state !== "active"}
          onClick={() => onCopy(digits)}
        />
      )}
    </div>
  )
}

export { OtpCode }
