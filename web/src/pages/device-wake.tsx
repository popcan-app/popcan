import { Field, InspectorBox, InspectorGroup, Select, SelectContent, SelectItem, SelectTrigger } from "@popcan/ui"
import type { DevicePrefs, DevicePrefsPatch } from "../api/api.gen"
import { t } from "../i18n"
import { isWakeInterval, wakeIntervals, wakeMinuteOptions, wakeSummary } from "./device-wake-model"

export function WakeInput({
  prefs,
  onPrefs,
}: {
  prefs: DevicePrefs | undefined
  onPrefs: (p: DevicePrefsPatch) => void
}) {
  const sleeps = prefs !== undefined && prefs.mode !== "always-on"
  const interval = prefs?.wakeForPush ?? "every30"
  const minutes = prefs?.wakeMinutes ?? 3
  const summary = prefs ? wakeSummary(prefs) : undefined
  return (
    <InspectorGroup title={t("devices.wake.title")}>
      <InspectorBox>
        <p className="text-muted-foreground">{sleeps ? t("devices.wake.description") : t("devices.wake.alwaysOn")}</p>
        <Field label={t("devices.wake.interval.label")}>
          <Select
            value={interval}
            disabled={!sleeps}
            onValueChange={(v) => {
              if (isWakeInterval(v)) onPrefs({ wakeForPush: v })
            }}
          >
            <SelectTrigger />
            <SelectContent>
              {wakeIntervals.map((w) => (
                <SelectItem key={w.value} value={w.value}>
                  {t(w.label)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field label={t("devices.wake.minutes.label")}>
          <Select
            value={String(minutes)}
            disabled={!sleeps || interval === "off"}
            onValueChange={(v) => onPrefs({ wakeMinutes: Number(v) })}
          >
            <SelectTrigger />
            <SelectContent>
              {wakeMinuteOptions(minutes).map((m) => (
                <SelectItem key={m} value={String(m)}>
                  {t("devices.wake.minutes.value", { minutes: m })}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        {summary ? (
          <p role="status" className="min-w-0 text-muted-foreground tabular-nums">
            {summary}
          </p>
        ) : null}
      </InspectorBox>
    </InspectorGroup>
  )
}
