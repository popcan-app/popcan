import { SettingsGroup, SettingsNote, SettingsRow, Switch } from "@popcan/ui"
import { Shield } from "lucide-react"
import { t, tOr } from "../i18n"
import { GROUPS, listOf, SPECIALS, toggled } from "../lib/app-settings"
import type { Settings } from "../lib/settings"
import { Toggle } from "./settings-parts"

function ListSwitch({
  s,
  k,
  item,
  allowed,
  label,
}: {
  s: Settings
  k: string
  item: string
  allowed: readonly string[]
  label: string
}) {
  const value = s.get(k)
  return (
    <Switch
      aria-label={label}
      checked={listOf(value, allowed).includes(item)}
      disabled={!s.ready}
      onCheckedChange={(on) => void s.put(k, toggled(value, item, on, allowed))}
    />
  )
}

export function AppsOnDevices({ s }: { s: Settings }) {
  const off = s.get("apps.grantAll") !== "true"
  return (
    <>
      <SettingsNote icon={<Shield />}>{t("settings.apps.note")}</SettingsNote>
      <SettingsGroup title={t("settings.apps.grant.title")}>
        <SettingsRow label={t("settings.apps.grantAll.label")} description={t("settings.apps.grantAll.description")}>
          <Toggle s={s} k="apps.grantAll" label={t("settings.apps.grantAll.label")} />
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.apps.special.title")}>
        {SPECIALS.map((x) => (
          <SettingsRow key={x} label={t(`settings.apps.special.${x}`)}>
            <ListSwitch
              s={s}
              k="apps.grantSpecial"
              item={x}
              allowed={SPECIALS}
              label={t(`settings.apps.special.${x}`)}
            />
          </SettingsRow>
        ))}
      </SettingsGroup>
      {off ? null : (
        <SettingsGroup
          title={t("settings.apps.exclude.title")}
          action={<span className="text-xs text-muted-foreground">{t("settings.apps.exclude.description")}</span>}
        >
          {GROUPS.map((g) => {
            const label = tOr(`apps.permission.${g}`, g)
            return (
              <SettingsRow key={g} label={label}>
                <ListSwitch s={s} k="apps.grantExclude" item={g} allowed={GROUPS} label={label} />
              </SettingsRow>
            )
          })}
        </SettingsGroup>
      )}
    </>
  )
}
