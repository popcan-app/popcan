import { SettingsRow, Switch } from "@popcan/ui"
import { modelRoles } from "../../api/api.gen"
import { t } from "../../i18n"
import { useQuery } from "../../lib/use-query"
import { textSwitch } from "./calls-model"

export function CallsToText({ mode, onChange }: { mode: string | undefined; onChange: (mode: string) => void }) {
  const roles = useQuery("model-roles", () => modelRoles())
  const s = textSwitch(
    mode,
    roles.data?.find((r) => r.role === "stt"),
  )
  const toggle = (on: boolean) => {
    if (on && s.place === "away" && !window.confirm(t("callsp.text.confirm", { address: s.address }))) return
    onChange(on ? s.next : "off")
  }
  const where = s.stopped
    ? t("callsp.text.stopped", { address: s.address })
    : s.place === "unset"
      ? t("callsp.text.unset")
      : t(s.place === "local" ? "callsp.text.local" : "callsp.text.away", { address: s.address })
  return (
    <SettingsRow
      label={t("callsp.text.label")}
      description={
        <span className="grid gap-0.5">
          {s.on ? null : <span>{t("callsp.text.off")}</span>}
          <span className={s.stopped || (s.on && s.place === "unset") ? "text-warn" : undefined}>{where}</span>
          <span>{t("callsp.text.hint")}</span>
        </span>
      }
    >
      <Switch
        aria-label={t("callsp.text.label")}
        checked={s.on}
        disabled={!s.on && s.place === "unset"}
        onCheckedChange={toggle}
      />
    </SettingsRow>
  )
}
