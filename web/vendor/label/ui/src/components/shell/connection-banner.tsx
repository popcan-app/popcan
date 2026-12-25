import { CloudOff } from "lucide-react"
import { useMemo, type ReactNode } from "react"
import { Button } from "../button"
import { Callout, type CalloutProps } from "../callout"

export interface ConnectionBannerLabels {
  lostLabel: string
  staleLabel: string
  retryLabel: string
}

export const connectionBannerLabels: ConnectionBannerLabels = {
  lostLabel: "No connection to your server",
  staleLabel: "What you see may be out of date.",
  retryLabel: "Try again",
}

export interface ConnectionBannerProps
  extends Omit<CalloutProps, "tone" | "icon" | "title" | "actions" | "variant">, Partial<ConnectionBannerLabels> {
  onRetry?: () => void
  retrying?: boolean
  children?: ReactNode
}

const cloud = <CloudOff />

function ConnectionBanner({
  onRetry,
  retrying = false,
  lostLabel = connectionBannerLabels.lostLabel,
  staleLabel = connectionBannerLabels.staleLabel,
  retryLabel = connectionBannerLabels.retryLabel,
  children,
  ...props
}: ConnectionBannerProps) {
  const retry = useMemo(
    () =>
      onRetry && (
        <Button size="sm" loading={retrying} onClick={onRetry}>
          {retryLabel}
        </Button>
      ),
    [onRetry, retrying, retryLabel],
  )
  return (
    <Callout
      data-connection="lost"
      variant="bar"
      tone="danger"
      icon={cloud}
      title={lostLabel}
      actions={retry}
      {...props}
    >
      {children ?? staleLabel}
    </Callout>
  )
}

export { ConnectionBanner }
