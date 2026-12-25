import { SettingsGroup, SettingsNote, SettingsRow } from "@popcan/ui"
import { Shield } from "lucide-react"
import { t } from "../../i18n"
import { Choice } from "./parts"
import type { BodyProps } from "./body"
import { MutedSenders } from "./muted"

export function Notifications({ s }: BodyProps) {
  return (
    <>
      <SettingsNote icon={<Shield />}>{t("settings.panel.notify.note")}</SettingsNote>
      <SettingsGroup title={t("settings.notify.reaches.title")}>
        <SettingsRow label={t("settings.notify.apps.label")}>
          <Choice
            s={s}
            k="notify.apps"
            label={t("settings.notify.apps.aria")}
            options={[
              ["inbox", t("settings.option.inboxOnly")],
              ["off", t("settings.option.off")],
            ]}
          />
        </SettingsRow>
        <SettingsRow label={t("settings.notify.failed.label")}>
          <Choice
            s={s}
            k="notify.failed"
            label={t("settings.notify.failed.label")}
            options={[
              ["inbox", t("settings.option.inboxOnly")],
              ["digest", t("settings.notify.failed.dailyDigest")],
            ]}
          />
        </SettingsRow>
      </SettingsGroup>
      <MutedSenders />
    </>
  )
}
