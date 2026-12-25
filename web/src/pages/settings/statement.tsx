import { SettingsGroup } from "@popcan/ui"
import { t } from "../../i18n"

const LIMITS = [
  "tree",
  "olderImage",
  "visible",
  "voice",
  "captions",
  "gestures",
  "motion",
  "columns",
  "tested",
] as const

export function Statement() {
  return (
    <SettingsGroup title={t("settings.accessibility.statement.title")}>
      <div className="grid min-w-0 gap-2 px-3 py-2 text-sm">
        <p>{t("settings.accessibility.statement.intro")}</p>
        <ul className="grid list-disc gap-1 ps-5 text-muted-foreground">
          {LIMITS.map((l) => (
            <li key={l}>{t(`settings.accessibility.statement.limit.${l}`)}</li>
          ))}
        </ul>
      </div>
    </SettingsGroup>
  )
}
