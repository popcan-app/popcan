import { ShieldAlert } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Tag } from "../tag"
import { countdown, displayText } from "./inbox-format"

export type ApprovalRisk = "low" | "medium" | "high"

const riskTones = { low: "neutral", medium: "warn", high: "danger" } as const

export type ApprovalPending = "allow" | "deny" | null

export interface ApprovalCardLabels {
  expiresLabel: (remaining: string) => string
  expiredLabel: string
  expiredReason: string
  allowLabel: string
  denyLabel: string
}

export const approvalCardLabels: ApprovalCardLabels = {
  expiresLabel: (remaining) => `expires in ${remaining}`,
  expiredLabel: "Expired",
  expiredReason: "This request expired before anyone answered.",
  allowLabel: "Allow once",
  denyLabel: "Deny",
}

export interface ApprovalCardProps extends Omit<ComponentProps<"section">, "title"> {
  headingAs?: "h2" | "h3" | "h4"
  title: string
  description?: string
  requester: string
  task?: string
  device?: string
  risk?: ApprovalRisk
  riskLabel?: string
  details?: ReactNode
  expiresAt: number
  now: number
  expiresLabel?: (remaining: string) => string
  expiredLabel?: string
  expiredReason?: ReactNode
  onAllow: () => void
  onDeny: () => void
  allowLabel?: string
  denyLabel?: string
  pending?: ApprovalPending
  disabled?: boolean
  disabledReason?: ReactNode
  footnote?: ReactNode
}

function ApprovalCard({
  title,
  description,
  requester,
  task,
  device,
  risk,
  riskLabel,
  details,
  expiresAt,
  now,
  expiresLabel = approvalCardLabels.expiresLabel,
  expiredLabel = approvalCardLabels.expiredLabel,
  expiredReason = approvalCardLabels.expiredReason,
  onAllow,
  onDeny,
  allowLabel = approvalCardLabels.allowLabel,
  denyLabel = approvalCardLabels.denyLabel,
  pending = null,
  disabled = false,
  disabledReason,
  footnote,
  headingAs: Heading = "h3",
  className,
  ...props
}: ApprovalCardProps) {
  const base = useId()
  const ids = { title: `${base}-title`, reason: `${base}-reason` }
  const timer = countdown(expiresAt, now)
  const blocked = timer.expired || disabled
  const reason = timer.expired ? expiredReason : disabled ? disabledReason : null
  const busy = pending !== null
  const safeTitle = displayText(title, 300).text
  const safeDescription = description === undefined ? "" : displayText(description).text
  const who = [requester, task ?? ""]
    .map((part) => displayText(part, 120).text)
    .filter((part) => part !== "")
    .join(" · ")
  const safeDevice = device === undefined ? "" : displayText(device, 120).text

  return (
    <section
      data-slot="approval-card"
      data-state={timer.expired ? "expired" : "open"}
      data-risk={risk}
      aria-labelledby={ids.title}
      aria-busy={busy || undefined}
      className={cn(
        "squircle grid min-w-0 gap-2.5 rounded-xl bg-surface p-3 text-foreground shadow-card inset-ring-[1.5px] inset-ring-agent/45",
        timer.expired && "inset-ring-border",
        className,
      )}
      {...props}
    >
      <div data-slot="approval-card-header" className="flex min-w-0 items-center gap-2.5">
        <span
          data-slot="approval-card-icon"
          aria-hidden
          className={cn(
            "squircle grid size-7 shrink-0 place-items-center rounded-md-plus [&_svg]:size-4",
            timer.expired ? "bg-muted text-muted-foreground" : "bg-agent text-agent-foreground",
          )}
        >
          <ShieldAlert />
        </span>
        <div className="grid min-w-0 flex-1">
          <Heading id={ids.title} className="min-w-0 text-sm font-semibold [overflow-wrap:anywhere]" dir="auto">
            {safeTitle}
          </Heading>
          <p data-slot="approval-card-requester" className="flex min-w-0 items-center text-xs text-muted-foreground">
            <span className="min-w-0 truncate" title={who} dir="auto">
              {who}
            </span>
            {safeDevice && (
              <span data-slot="approval-card-device" className="flex min-w-0 shrink items-center">
                <span aria-hidden className="shrink-0 px-1">
                  ·
                </span>
                <span className="min-w-0 truncate" title={safeDevice} dir="auto">
                  {safeDevice}
                </span>
              </span>
            )}
            <span aria-hidden className="shrink-0 px-1">
              ·
            </span>
            <span
              data-slot="approval-card-expiry"
              role="timer"
              className={cn("shrink-0 tabular-nums", timer.expired && "text-danger")}
            >
              {timer.expired ? expiredLabel : expiresLabel(timer.text)}
            </span>
          </p>
        </div>
        {risk && riskLabel && (
          <Tag data-slot="approval-card-risk" data-level={risk} tone={riskTones[risk]} size="sm">
            {riskLabel}
          </Tag>
        )}
      </div>
      {safeDescription && (
        <p
          data-slot="approval-card-description"
          className="min-w-0 text-sm leading-normal whitespace-pre-line [overflow-wrap:anywhere]"
          dir="auto"
        >
          {safeDescription}
        </p>
      )}
      {details && (
        <div data-slot="approval-card-details" className="min-w-0">
          {details}
        </div>
      )}
      <div data-slot="approval-card-actions" className="flex min-w-0 flex-wrap items-center gap-2">
        <Button
          data-slot="approval-card-allow"
          variant="agent"
          onClick={onAllow}
          loading={pending === "allow"}
          disabled={blocked || pending === "deny"}
          aria-describedby={reason ? ids.reason : undefined}
        >
          {allowLabel}
        </Button>
        <Button
          data-slot="approval-card-deny"
          onClick={onDeny}
          loading={pending === "deny"}
          disabled={blocked || pending === "allow"}
          aria-describedby={reason ? ids.reason : undefined}
        >
          {denyLabel}
        </Button>
        {footnote && (
          <span
            data-slot="approval-card-footnote"
            className="ms-auto min-w-0 text-end text-2xs text-muted-foreground [overflow-wrap:anywhere]"
          >
            {footnote}
          </span>
        )}
      </div>
      <p
        id={ids.reason}
        data-slot="approval-card-reason"
        role="status"
        className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere] empty:hidden"
      >
        {reason}
      </p>
    </section>
  )
}

export { ApprovalCard }
