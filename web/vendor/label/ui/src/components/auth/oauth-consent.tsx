import { CircleAlert, ShieldAlert } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Pill } from "../tag"

export interface OAuthCapability {
  id: string
  label: string
  description?: ReactNode
  risky?: boolean
}

export interface OAuthConsentProps extends Omit<ComponentProps<"div">, "title"> {
  clientName: string
  clientDetail?: string
  capabilities: readonly OAuthCapability[]
  onAllow: () => void
  onDeny: () => void
  pending?: "allow" | "deny" | null
  error?: ReactNode
  note?: ReactNode
  maxItems?: number
  title?: (client: ReactNode) => ReactNode
  capabilitiesLabel?: string
  riskyLabel?: string
  allowLabel?: string
  denyLabel?: string
  moreLabel?: (count: number) => string
}

export interface OAuthConsentLabels {
  title: (client: ReactNode) => ReactNode
  capabilitiesLabel: string
  riskyLabel: string
  allowLabel: string
  denyLabel: string
  moreLabel: (count: number) => string
}

export const oauthConsentLabels: OAuthConsentLabels = {
  title: (client) => <>{client} wants access</>,
  capabilitiesLabel: "It will be able to",
  riskyLabel: "Risky",
  allowLabel: "Allow",
  denyLabel: "Deny",
  moreLabel: (count) => (count === 1 ? "1 more capability" : `${count} more capabilities`),
}

function OAuthConsent({
  clientName,
  clientDetail,
  capabilities,
  onAllow,
  onDeny,
  pending = null,
  error,
  note,
  maxItems = 30,
  title = oauthConsentLabels.title,
  capabilitiesLabel = oauthConsentLabels.capabilitiesLabel,
  riskyLabel = oauthConsentLabels.riskyLabel,
  allowLabel = oauthConsentLabels.allowLabel,
  denyLabel = oauthConsentLabels.denyLabel,
  moreLabel = oauthConsentLabels.moreLabel,
  className,
  ...props
}: OAuthConsentProps) {
  const titleId = useId()
  const listId = useId()
  const shown = capabilities.slice(0, Math.max(0, maxItems))
  const hidden = capabilities.length - shown.length
  const busy = pending !== null
  const hasError = error !== undefined && error !== null && error !== false && error !== ""
  return (
    <div
      data-slot="oauth-consent"
      role="group"
      aria-labelledby={titleId}
      aria-busy={busy || undefined}
      className={cn("grid min-w-0 gap-4", className)}
      {...props}
    >
      <div className="grid min-w-0 gap-1">
        <h2 id={titleId} className="min-w-0 text-base font-semibold [overflow-wrap:anywhere]">
          {title(
            <bdi data-slot="oauth-consent-client" className="font-semibold">
              {clientName}
            </bdi>,
          )}
        </h2>
        {clientDetail && (
          <p className="min-w-0 font-mono text-xs text-muted-foreground [overflow-wrap:anywhere]">
            <bdi>{clientDetail}</bdi>
          </p>
        )}
      </div>
      <div className="grid min-w-0 gap-1.5">
        <p id={listId} className="text-xs font-medium text-muted-foreground">
          {capabilitiesLabel}
        </p>
        <ul aria-labelledby={listId} data-slot="oauth-consent-capabilities" className="grid min-w-0 gap-1">
          {shown.map((capability) => (
            <li
              key={capability.id}
              data-slot="oauth-capability"
              data-risky={capability.risky || undefined}
              className={cn(
                "grid min-w-0 gap-0.5 rounded-lg px-3 py-2",
                capability.risky ? "bg-warn-soft" : "bg-surface-2",
              )}
            >
              <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
                <span className="min-w-0 text-sm font-medium [overflow-wrap:anywhere]" dir="auto">
                  {capability.label}
                </span>
                {capability.risky && (
                  <Pill tone="warn" size="sm">
                    <ShieldAlert aria-hidden />
                    <span className="truncate">{riskyLabel}</span>
                  </Pill>
                )}
              </span>
              {capability.description && (
                <span className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">
                  {capability.description}
                </span>
              )}
            </li>
          ))}
        </ul>
        {hidden > 0 && <p className="text-xs text-muted-foreground tabular-nums">{moreLabel(hidden)}</p>}
      </div>
      {note && <p className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">{note}</p>}
      <div data-slot="oauth-consent-error" aria-live="assertive" className="-mt-4 min-w-0 not-empty:mt-0">
        {hasError && (
          <p className="flex min-w-0 items-start gap-1.5 text-sm text-danger [overflow-wrap:anywhere] [&_svg]:mt-0.5 [&_svg]:size-4 [&_svg]:shrink-0">
            <CircleAlert aria-hidden />
            <span className="min-w-0">{error}</span>
          </p>
        )}
      </div>
      <div data-slot="oauth-consent-actions" className="flex min-w-0 flex-wrap justify-end gap-2">
        <Button loading={pending === "deny"} disabled={busy} onClick={onDeny}>
          {denyLabel}
        </Button>
        <Button variant="primary" loading={pending === "allow"} disabled={busy} onClick={onAllow}>
          {allowLabel}
        </Button>
      </div>
    </div>
  )
}

export { OAuthConsent }
