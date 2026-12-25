import { Button, RadioGroup, RadioGroupItem, SettingsGroup, SettingsNote, SettingsRow } from "@popcan/ui"
import { Eye, ShieldCheck } from "lucide-react"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { KEPT, keepApp, keptApps } from "../../lib/reading"
import type { Settings } from "../../lib/settings"

export const READING = ["hidden", "visible", "off"] as const

export function Reading({ s }: { s: Settings }) {
  const kept = keptApps(s.get(KEPT))
  return (
    <>
      <SettingsGroup title={t("settings.accessibility.reading.title")}>
        <SettingsNote icon={<Eye />}>{t("settings.accessibility.reading.note")}</SettingsNote>
        <RadioGroup
          variant="row"
          aria-label={t("settings.accessibility.reading.label")}
          value={s.get("a11y.reading")}
          disabled={!s.ready}
          onValueChange={(v) => void attempt(() => s.put("a11y.reading", v))}
        >
          {READING.map((r) => (
            <RadioGroupItem
              key={r}
              value={r}
              label={t(`settings.accessibility.reading.${r}.label`)}
              description={t(`settings.accessibility.reading.${r}.description`)}
            />
          ))}
        </RadioGroup>
        <SettingsNote icon={<ShieldCheck />}>{t("settings.accessibility.reading.sensitive")}</SettingsNote>
      </SettingsGroup>
      <SettingsGroup title={t("settings.accessibility.kept.title")}>
        <SettingsNote>{t("settings.accessibility.kept.description")}</SettingsNote>
        {s.ready && kept.length === 0 ? <SettingsRow label={t("settings.accessibility.kept.empty")} /> : null}
        {kept.map((app) => (
          <SettingsRow key={app} label={app}>
            <Button
              size="sm"
              variant="flat"
              aria-label={t("settings.accessibility.kept.removeLabel", { app })}
              onClick={() => void attempt(() => keepApp(app, false).then(s.reload))}
            >
              {t("settings.accessibility.kept.remove")}
            </Button>
          </SettingsRow>
        ))}
      </SettingsGroup>
    </>
  )
}
