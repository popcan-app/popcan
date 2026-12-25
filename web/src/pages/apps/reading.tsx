import { SettingsRow, Switch } from "@popcan/ui"
import { useState } from "react"
import { t } from "../../i18n"
import { ErrorLine, useAct } from "../../lib/act"
import { KEPT, keepApp, keptApps } from "../../lib/reading"
import { useSettings } from "../../lib/settings"

export function ReadingRow({ pkg }: { pkg: string }) {
  const s = useSettings()
  const value = s.get(KEPT)
  const [picked, setPicked] = useState<{ on: boolean; over: string }>()
  const { busy, error, act } = useAct(s.reload)
  const on = picked && picked.over === value ? picked.on : keptApps(value).includes(pkg)
  const set = (next: boolean) => {
    setPicked({ on: next, over: value })
    act("reading", async () => {
      try {
        await keepApp(pkg, next)
      } catch (e) {
        setPicked(undefined)
        throw e
      }
    })
  }
  return (
    <>
      <SettingsRow label={t("apps.reading.label")} description={t("apps.reading.text")}>
        <Switch
          aria-label={t("apps.reading.label")}
          checked={on}
          disabled={!s.ready || busy !== undefined}
          onCheckedChange={set}
        />
      </SettingsRow>
      <ErrorLine text={error ?? (s.error && !s.ready ? s.error.message : undefined)} />
    </>
  )
}
