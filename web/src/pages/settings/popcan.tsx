import { SettingsGroup, SettingsNote, SettingsRow } from "@popcan/ui"
import { Eye, Globe } from "lucide-react"
import { linkStatus, type LinkStatus } from "../../api/api.gen"
import { t } from "../../i18n"
import { useQuery } from "../../lib/use-query"
import { Mono } from "./parts"
import { LinkIdentity } from "./link-id"
import type { BodyProps } from "./body"

export function PopcanLink({ s }: BodyProps) {
  const status = useQuery("link-status-settings", () => linkStatus(), 60_000).data
  const receives = (what: LinkStatus["receives"][number]) =>
    status ? t(status.receives.includes(what) ? "settings.panel.link.news.on" : "settings.panel.link.none") : "\u2026"
  return (
    <>
      <SettingsNote icon={<Eye />}>{t("settings.panel.link.note")}</SettingsNote>
      <SettingsGroup title={t("settings.panel.link.title")}>
        <SettingsRow
          icon={<Globe />}
          label={<Mono>{s.get("link.portal")}</Mono>}
          description={t("settings.panel.link.state.how")}
        >
          {status ? t(status.enabled ? "settings.panel.link.state.on" : "settings.panel.link.state.off") : "\u2026"}
        </SettingsRow>
        <SettingsRow
          label={t("settings.panel.link.news.label")}
          description={t("settings.panel.link.news.description")}
        >
          {receives("news-request")}
        </SettingsRow>
        <SettingsRow
          label={t("settings.panel.link.achievements.label")}
          description={t("settings.panel.link.achievements.description")}
        >
          {receives("id-request")}
        </SettingsRow>
      </SettingsGroup>
      <LinkIdentity />
    </>
  )
}
