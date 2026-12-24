import { AppAccessRow, Panel, SettingsSelect } from "@popcan/ui"
import { t } from "../../../i18n"
import { kitProps } from "../../../i18n/kit.gen"
import { isWakeInterval, wakeIntervals, wakeMinuteOptions, wakeSummary } from "../../device-wake-model"
import { ErrorLine } from "../../../lib/act"
import { Title } from "../parts"
import type { PhoneProps } from "./parts"

const MODES = ["on-demand", "eco", "always-on"] as const
const modeKeys = { "on-demand": "onDemand", eco: "eco", "always-on": "alwaysOn" } as const
const IDLE = [5, 10, 15, 30, 60, 120]

export function SleepPanel({ prefs, setPrefs, prefsError }: Pick<PhoneProps, "prefs" | "setPrefs" | "prefsError">) {
  const sleeps = prefs !== undefined && prefs.mode !== "always-on"
  const idle = prefs?.idleMinutes ?? 0
  const interval = prefs?.wakeForPush ?? "every30"
  const minutes = prefs?.wakeMinutes ?? 3
  const summary = prefs ? wakeSummary(prefs) : undefined
  return (
    <Panel as="section" padding="lg" className="gap-3" aria-busy={!prefs || undefined}>
      <Title>{t("apps.phone.sleep.title")}</Title>
      <div>
        <AppAccessRow
          {...kitProps.appAccessRow}
          layout="stacked"
          label={t("apps.phone.sleep.mode")}
          options={MODES.map((m) => ({
            value: m,
            label: t(`apps.phone.sleep.choice.${modeKeys[m]}.label`),
            description: t(`apps.phone.sleep.choice.${modeKeys[m]}.text`),
          }))}
          value={prefs?.mode}
          onValueChange={(v) => {
            const mode = MODES.find((m) => m === v)
            if (mode) setPrefs({ mode })
          }}
          pending={!prefs}
        />
        {sleeps ? (
          <>
            <AppAccessRow
              {...kitProps.appAccessRow}
              label={t("apps.phone.sleep.after")}
              description={t("apps.phone.sleep.afterText")}
              control={
                <SettingsSelect
                  label={t("apps.phone.sleep.after")}
                  value={String(idle)}
                  onValueChange={(v) => setPrefs({ idleMinutes: Number(v) })}
                  options={[...new Set([0, ...IDLE, idle])]
                    .toSorted((a, b) => a - b)
                    .map((m) => ({
                      value: String(m),
                      label: m === 0 ? t("apps.phone.sleep.never") : t("devices.wake.minutes.value", { minutes: m }),
                    }))}
                />
              }
            />
            <AppAccessRow
              {...kitProps.appAccessRow}
              label={t("devices.wake.interval.label")}
              description={t("devices.wake.description")}
              control={
                <SettingsSelect
                  label={t("devices.wake.interval.label")}
                  value={interval}
                  onValueChange={(v) => {
                    if (isWakeInterval(v)) setPrefs({ wakeForPush: v })
                  }}
                  options={wakeIntervals.map((w) => ({ value: w.value, label: t(w.label) }))}
                />
              }
            />
            {interval === "off" ? null : (
              <AppAccessRow
                {...kitProps.appAccessRow}
                label={t("devices.wake.minutes.label")}
                description={summary}
                control={
                  <SettingsSelect
                    label={t("devices.wake.minutes.label")}
                    value={String(minutes)}
                    onValueChange={(v) => setPrefs({ wakeMinutes: Number(v) })}
                    options={wakeMinuteOptions(minutes).map((m) => ({
                      value: String(m),
                      label: t("devices.wake.minutes.value", { minutes: m }),
                    }))}
                  />
                }
              />
            )}
          </>
        ) : null}
      </div>
      <ErrorLine text={prefsError} />
    </Panel>
  )
}
