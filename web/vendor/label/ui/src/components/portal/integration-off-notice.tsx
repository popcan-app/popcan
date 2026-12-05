import { Settings, Unplug } from "lucide-react"
import { useMemo, type ReactNode } from "react"
import { Button } from "../button"
import { Callout, type CalloutProps } from "../callout"

export interface IntegrationOffNoticeProps extends Omit<CalloutProps, "title" | "actions" | "tone"> {
  title: string
  description: ReactNode
  actionLabel: string
  onOpenSettings: () => void
}

const offIcon = <Unplug />

function IntegrationOffNotice({
  title,
  description,
  actionLabel,
  onOpenSettings,
  icon = offIcon,
  ...props
}: IntegrationOffNoticeProps) {
  const action = useMemo(
    () => (
      <Button size="sm" onClick={onOpenSettings}>
        <Settings aria-hidden />
        {actionLabel}
      </Button>
    ),
    [actionLabel, onOpenSettings],
  )
  return (
    <Callout data-slot="integration-off-notice" tone="neutral" icon={icon} title={title} actions={action} {...props}>
      {description}
    </Callout>
  )
}

export { IntegrationOffNotice }
