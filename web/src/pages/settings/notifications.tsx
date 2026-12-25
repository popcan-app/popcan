import { useMemo } from "react"
import { t } from "../../i18n"
import type { Settings } from "../../lib/settings"
import type { BodyProps } from "./body"
import { useHead } from "./head"
import { MutedSenders } from "./muted"
import { Group, Row, SettingPick } from "./quiet"

/** Push does not reach a browser yet, so the server treats it like the Inbox and so does the page. */
const withoutPush = (s: Settings): Settings => ({
  ...s,
  get: (k) => (s.get(k) === "push" ? "inbox" : s.get(k)),
})

export function Notifications({ s: all }: BodyProps) {
  const s = withoutPush(all)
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
            ["inbox", t("settings.notify.inbox")],
            ["off", t("settings.option.off")],
          ]}
        />
        <SettingPick
          s={s}
          k="notify.failed"
          label={t("settings.notify.failed.label")}
          options={[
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
      <MutedSenders />
    </>
  )
}
