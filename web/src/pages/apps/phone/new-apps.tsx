import { Callout, SettingsGroup, SettingsRow, Skeleton, Switch } from "@popcan/ui"
import { useState } from "react"
import { devicesPrefsUpdate } from "../../../api/api.gen"
import { t } from "../../../i18n"
import { GROUPS, listOf, SPECIALS, toggled } from "../../../lib/app-settings"
import { useSettings } from "../../../lib/settings"
import { ErrorLine, useAct } from "../../../lib/act"
import { Page } from "../parts"
import { PhoneHead, type PhoneProps } from "./parts"

export function NewAppsPage({ prefs, reload }: PhoneProps) {
  const s = useSettings()
  const { busy, error, act } = useAct(reload)
  const [shown, setShown] = useState<boolean>()
  const own = prefs?.grantPermissions ?? "default"
  const on = shown ?? (own === "default" ? s.get("apps.grantAll") === "true" : own === "all")
  const off = !s.ready || !prefs || busy !== undefined
  const grant = (next: boolean) => {
    setShown(next)
    act("grant", async () => {
      try {
        await s.put("apps.grantAll", String(next))
        if (own !== "default") await devicesPrefsUpdate({ grantPermissions: "default" })
      } catch (e) {
        setShown(undefined)
        throw e
      }
    })
  }
  const flip = (key: string, item: string, allowed: readonly string[]) => (value: boolean) =>
    act(`${key}:${item}`, () => s.put(key, toggled(s.get(key), item, value, allowed)))
  return (
    <>
      <PhoneHead title={t("apps.phone.newApps.title")} />
      <Page>
        <p className="text-sm text-muted-foreground">{t("apps.phone.newApps.text")}</p>
        <ErrorLine text={error} />
        {s.ready ? null : <Skeleton className="h-12 w-full rounded-xl" />}
        <SettingsGroup>
          <SettingsRow label={t("apps.phone.newApps.grant")} description={t("apps.phone.newApps.grantText")}>
            <Switch aria-label={t("apps.phone.newApps.grant")} checked={on} disabled={off} onCheckedChange={grant} />
          </SettingsRow>
        </SettingsGroup>
        {!s.ready || !prefs ? null : on ? (
          <SettingsGroup title={t("apps.phone.newApps.except")}>
            {GROUPS.map((g) => (
              <SettingsRow key={g} label={t(`apps.permission.${g}`)} description={t(`apps.hint.${g}`)}>
                <Switch
                  aria-label={t(`apps.permission.${g}`)}
                  checked={listOf(s.get("apps.grantExclude"), GROUPS).includes(g)}
                  disabled={off}
                  onCheckedChange={flip("apps.grantExclude", g, GROUPS)}
                />
              </SettingsRow>
            ))}
          </SettingsGroup>
        ) : (
          <Callout tone="neutral" title={t("apps.phone.newApps.offTitle")}>
            {t("apps.phone.newApps.offText")}
          </Callout>
        )}
        <SettingsGroup title={t("apps.phone.newApps.always")}>
          {SPECIALS.map((x) => (
            <SettingsRow key={x} label={t(`apps.phone.newApps.special.${x}`)}>
              <Switch
                aria-label={t(`apps.phone.newApps.special.${x}`)}
                checked={listOf(s.get("apps.grantSpecial"), SPECIALS).includes(x)}
                disabled={off}
                onCheckedChange={flip("apps.grantSpecial", x, SPECIALS)}
              />
            </SettingsRow>
          ))}
        </SettingsGroup>
      </Page>
    </>
  )
}
