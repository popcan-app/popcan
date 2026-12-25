import { LinkRow, LinkRowList } from "@popcan/ui"
import { KeyRound, Link, Plug, Shield } from "lucide-react"
import { t } from "../i18n"
import { followLink } from "../lib/router"

const links = [
  { id: "connections", icon: <Plug />, label: t("agent.connections.label"), href: "/agent?tab=connections" },
  { id: "policy", icon: <Shield />, label: t("approvals.link.label"), href: "/agent?tab=settings" },
  { id: "access", icon: <KeyRound />, label: t("settings.nav.access.label"), href: "/settings/access" },
  { id: "claude", icon: <Link />, label: t("settings.nav.claude.label"), href: "/settings/claude" },
]

export function AgentLinks() {
  return (
    <div onClick={followLink}>
      <LinkRowList>
        {links.map(({ id, ...link }) => (
          <LinkRow key={id} {...link} action={t("common.action.open")} />
        ))}
      </LinkRowList>
    </div>
  )
}
