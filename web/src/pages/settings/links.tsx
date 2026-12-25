import { LinkRow, LinkRowList } from "@popcan/ui"
import type { ReactNode } from "react"
import { t } from "../../i18n"
import { followLink } from "../../lib/router"
import { placeOf, settingsPath, type SettingsPageId } from "./map"

/** The rows that open pages inside a page of Settings. */
export function PartLinks({ parts, children }: { parts: readonly SettingsPageId[]; children?: ReactNode }) {
  return (
    <nav aria-label={t("settings.map.more")} onClick={followLink}>
      <LinkRowList variant="plain">
        {parts.map((id) => (
          <LinkRow key={id} label={t(placeOf(id).label)} description={t(placeOf(id).about)} href={settingsPath(id)} />
        ))}
        {children}
      </LinkRowList>
    </nav>
  )
}
