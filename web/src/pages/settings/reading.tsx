import { RadioGroup, RadioGroupItem } from "@popcan/ui"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { KEPT, keepApp, keptApps } from "../../lib/reading"
import type { Settings } from "../../lib/settings"
import { Act, Group, NoRows, Quiet, Row } from "./quiet"

export const READING = ["hidden", "visible", "off"] as const

export function Reading({ s }: { s: Settings }) {
  const kept = keptApps(s.get(KEPT))
  return (
    <>
      <div className="grid min-w-0 gap-3">
        <Group title={t("settings.accessibility.reading.title")} description={t("settings.accessibility.reading.note")}>
          <RadioGroup
            aria-label={t("settings.accessibility.reading.label")}
            value={s.get("a11y.reading")}
            disabled={!s.ready}
            onValueChange={(v) => void attempt(() => s.put("a11y.reading", v))}
            className="gap-4 py-4"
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
        </Group>
        {s.get("a11y.reading") === "off" ? (
          <p role="status" className="max-w-[64ch] text-sm text-warn">
            {t("settings.accessibility.reading.sensitiveOff")}
          </p>
        ) : (
          <Quiet>{t("settings.accessibility.reading.sensitive")}</Quiet>
        )}
      </div>
      <Group title={t("settings.accessibility.kept.title")} description={t("settings.accessibility.kept.description")}>
        {s.ready && kept.length === 0 && <NoRows>{t("settings.accessibility.kept.empty")}</NoRows>}
        {kept.map((app) => (
          <Row key={app} label={app}>
            <Act
              aria-label={t("settings.accessibility.kept.removeLabel", { app })}
              onClick={() => void attempt(() => keepApp(app, false).then(s.reload))}
            >
              {t("settings.accessibility.kept.remove")}
            </Act>
          </Row>
        ))}
      </Group>
    </>
  )
}
