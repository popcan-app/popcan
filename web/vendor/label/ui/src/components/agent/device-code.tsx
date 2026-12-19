import { ExternalLink, LoaderCircle, TimerOff } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { CopyButton } from "../data-display/copy-button"
import { countdownLabel, groupUserCode, safeHttpUrl } from "./agent-format"

export interface DeviceCodeLabels {
  instruction: string
  waitingLabel: string
  expiresLabel: (remaining: string) => string
  expiredLabel: string
  codeLabel: string
  copyLabel: string
  copiedLabel: string
  cancelLabel: string
  restartLabel: string
}

export const deviceCodeLabels: DeviceCodeLabels = {
  instruction: "Open the sign-in page on any device and enter this code",
  waitingLabel: "Waiting for you to sign in",
  expiresLabel: (remaining) => `Expires in ${remaining}`,
  expiredLabel: "The code expired",
  codeLabel: "Sign-in code",
  copyLabel: "Copy code",
  copiedLabel: "Copied",
  cancelLabel: "Cancel",
  restartLabel: "Get a new code",
}

export interface DeviceCodeProps extends Omit<ComponentProps<"div">, "children" | "onCopy"> {
  userCode: string
  verificationUrl: string
  expiresAt: number
  now: number
  instruction?: ReactNode
  waiting?: boolean
  waitingLabel?: string
  expiresLabel?: (remaining: string) => string
  expiredLabel?: string
  codeLabel?: string
  onCopy?: (code: string) => void
  copied?: boolean
  copyLabel?: string
  copiedLabel?: string
  onCancel?: () => void
  cancelLabel?: string
  onRestart?: () => void
  restartLabel?: string
}

function DeviceCode({
  userCode,
  verificationUrl,
  expiresAt,
  now,
  instruction = deviceCodeLabels.instruction,
  waiting = true,
  waitingLabel = deviceCodeLabels.waitingLabel,
  expiresLabel = deviceCodeLabels.expiresLabel,
  expiredLabel = deviceCodeLabels.expiredLabel,
  codeLabel = deviceCodeLabels.codeLabel,
  onCopy,
  copied = false,
  copyLabel = deviceCodeLabels.copyLabel,
  copiedLabel = deviceCodeLabels.copiedLabel,
  onCancel,
  cancelLabel = deviceCodeLabels.cancelLabel,
  onRestart,
  restartLabel = deviceCodeLabels.restartLabel,
  className,
  ...props
}: DeviceCodeProps) {
  const remaining = expiresAt - now
  const expired = !Number.isFinite(remaining) || remaining <= 0
  const groups = groupUserCode(userCode).map((text, position) => ({ text, at: position * 4 }))
  const url = safeHttpUrl(verificationUrl)

  return (
    <div
      data-slot="device-code"
      data-state={expired ? "expired" : waiting ? "waiting" : "idle"}
      className={cn(
        "grid min-w-0 justify-items-center gap-1 rounded-lg bg-surface-2 p-3 text-center text-xs",
        className,
      )}
      {...props}
    >
      <p className="min-w-0 text-muted-foreground [overflow-wrap:anywhere]">{instruction}</p>
      {url ? (
        <a
          data-slot="device-code-link"
          href={url}
          target="_blank"
          rel="noreferrer noopener"
          dir="ltr"
          className="inline-flex max-w-full min-w-0 items-center gap-1 rounded-xs font-medium text-primary underline-offset-2 outline-hidden hover:underline focus-visible:outline-2 focus-visible:outline-ring [&_svg]:size-3.5 [&_svg]:shrink-0"
        >
          <span className="min-w-0 [overflow-wrap:anywhere]">{url}</span>
          <ExternalLink aria-hidden />
        </a>
      ) : (
        <span data-slot="device-code-link" dir="ltr" className="min-w-0 font-mono [overflow-wrap:anywhere]">
          {verificationUrl}
        </span>
      )}
      <div className="flex max-w-full min-w-0 items-center gap-1">
        <p
          data-slot="device-code-value"
          dir="ltr"
          className={cn(
            "flex min-w-0 flex-wrap justify-center gap-x-3 font-mono text-[1.375rem] font-semibold tracking-[0.08em] tabular-nums",
            expired && "text-muted-foreground line-through",
          )}
        >
          <span className="sr-only">{`${codeLabel}: ${groups.map((group) => group.text).join(" ")}`}</span>
          {groups.map((group) => (
            <span key={group.at} aria-hidden>
              {group.text}
            </span>
          ))}
        </p>
        {onCopy && !expired && (
          <CopyButton
            copied={copied}
            copyLabel={copyLabel}
            copiedLabel={copiedLabel}
            onClick={() => onCopy(userCode)}
          />
        )}
      </div>
      <p
        data-slot="device-code-status"
        className={cn(
          "flex min-w-0 items-center gap-1.5 [&_svg]:size-3.5 [&_svg]:shrink-0",
          expired ? "text-danger" : "text-muted-foreground",
        )}
      >
        {expired ? (
          <>
            <TimerOff aria-hidden />
            <span className="min-w-0">{expiredLabel}</span>
          </>
        ) : (
          <>
            {waiting && <LoaderCircle aria-hidden className="motion-safe:animate-spin" />}
            <span className="min-w-0">
              {waiting && `${waitingLabel} · `}
              <span className="tabular-nums">{expiresLabel(countdownLabel(remaining))}</span>
            </span>
          </>
        )}
      </p>
      <span role="status" className="sr-only">
        {expired ? expiredLabel : waiting ? waitingLabel : ""}
      </span>
      {(onCancel || (expired && onRestart)) && (
        <div className="flex flex-wrap justify-center gap-2">
          {expired && onRestart && (
            <Button size="sm" variant="primary" onClick={onRestart}>
              {restartLabel}
            </Button>
          )}
          {onCancel && (
            <Button size="sm" onClick={onCancel}>
              {cancelLabel}
            </Button>
          )}
        </div>
      )}
    </div>
  )
}

export { DeviceCode }
