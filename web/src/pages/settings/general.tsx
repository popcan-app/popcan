import { SegmentedControl, SegmentedControlItem, SettingsGroup, SettingsRow } from "@popcan/ui"
import { useMemo } from "react"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { useShellStatus } from "../../shell/status"
import { Choice, Seg, TextSetting, Toggle } from "./parts"
import { supportedZones, timeZones } from "./model"
import { Weather } from "./weather"
import type { BodyProps } from "./body"

export function General({ s }: BodyProps) {
  const zones = useMemo(() => supportedZones(), [])
  const zone = s.get("server.timeZone")
  const shell = useShellStatus()
  const panel = (k: string) => (v: string) => void attempt(() => s.put(k, v).then(shell.reload))
  return (
    <>
      <SettingsGroup title={t("settings.general.server.title")}>
        <SettingsRow label={t("settings.general.name.label")} description={t("settings.general.name.description")}>
          <TextSetting s={s} k="server.name" label={t("settings.general.name.aria")} />
        </SettingsRow>
        <SettingsRow label={t("settings.general.owner.label")} description={t("settings.general.owner.description")}>
          <TextSetting s={s} k="server.ownerName" label={t("settings.general.owner.aria")} />
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.general.region.title")}>
        <SettingsRow
          label={t("settings.general.language.label")}
          description={t("settings.panel.general.languageNote")}
        >
          <Choice
            s={s}
            k="panel.language"
            label={t("settings.general.language.label")}
            options={(s.def("panel.language")?.options ?? ["en"]).map((l) => [l, languageName(l)] as const)}
          />
        </SettingsRow>
        <SettingsRow
          label={t("settings.general.timeZone.label")}
          description={t("settings.general.timeZone.description")}
        >
          <Choice
            s={s}
            k="server.timeZone"
            label={t("settings.general.timeZone.label")}
            options={[
              ["", t("settings.panel.general.serverZone")] as const,
              ...timeZones(zone, zones).map((z) => [z, z] as const),
            ]}
          />
        </SettingsRow>
        <SettingsRow label={t("settings.general.weekStart.label")}>
          <Seg
            s={s}
            k="panel.weekStart"
            label={t("settings.general.weekStart.label")}
            options={[
              ["mon", t("settings.general.weekStart.monday")],
              ["sun", t("settings.general.weekStart.sunday")],
            ]}
          />
        </SettingsRow>
        <SettingsRow label={t("settings.general.timeFormat.label")}>
          <SegmentedControl
            aria-label={t("settings.general.timeFormat.label")}
            value={s.get("panel.timeFormat")}
            onValueChange={(v) => v && panel("panel.timeFormat")(v)}
          >
            <SegmentedControlItem value="24" disabled={!s.ready}>
              {t("settings.general.timeFormat.hours24")}
            </SegmentedControlItem>
            <SegmentedControlItem value="12" disabled={!s.ready}>
              {t("settings.general.timeFormat.hours12")}
            </SegmentedControlItem>
          </SegmentedControl>
        </SettingsRow>
      </SettingsGroup>
      <Weather s={s} />
      <SettingsGroup title={t("settings.general.behaviour.title")}>
        <SettingsRow label={t("settings.general.openOn.label")}>
          <Choice
            s={s}
            k="panel.openOn"
            label={t("settings.general.openOn.label")}
            onChange={panel("panel.openOn")}
            options={[
              ["overview", t("settings.general.openOn.overview")],
              ["phone", t("settings.general.openOn.phone")],
              ["inbox", t("settings.general.openOn.inbox")],
              ["last", t("settings.general.openOn.lastPage")],
            ]}
          />
        </SettingsRow>
        <SettingsRow
          label={t("settings.general.shortcuts.label")}
          description={t("settings.general.shortcuts.description")}
        >
          <Toggle
            s={s}
            k="panel.shortcuts"
            label={t("settings.general.shortcuts.label")}
            onChange={panel("panel.shortcuts")}
          />
        </SettingsRow>
      </SettingsGroup>
    </>
  )
}

export function languageName(code: string): string {
  try {
    return new Intl.DisplayNames([code], { type: "language" }).of(code) ?? code
  } catch {
    return code
  }
}
