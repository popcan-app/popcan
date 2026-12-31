import { useMemo } from "react"
import { t } from "../../i18n"
import type { BodyProps } from "./body"
import { useHead } from "./head"
import { MutedSenders } from "./muted"
import { PushDevices } from "./push-devices"
import { Group, Row, SettingPick } from "./quiet"

export function Notifications({ s, now }: BodyProps) {
  useHead(useMemo(() => ({ description: t("settings.panel.notify.note") }), []))
  return (
    <>
      <Group title={t("settings.notify.reaches.title")}>
        <SettingPick
          s={s}
          k="notify.apps"
          label={t("settings.notify.apps.label")}
          hint={t("settings.notify.apps.description")}
          options={[
            ["push", t("settings.notify.apps.push")],
            ["inbox", t("settings.notify.inbox")],
            ["off", t("settings.option.off")],
          ]}
        />
        <SettingPick
          s={s}
          k="notify.failed"
          label={t("settings.notify.failed.label")}
          options={[
            ["push", t("settings.notify.failed.push")],
            ["inbox", t("settings.notify.failed.now")],
            ["digest", t("settings.notify.failed.dailyDigest")],
          ]}
        />
        <Row
          label={t("settings.notify.questions.label")}
          hint={t("settings.notify.questions.description")}
          value={t("settings.notify.questions.value")}
        />
      </Group>
      <PushDevices now={now} />
      <MutedSenders />
    </>
  )
}
