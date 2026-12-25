import { RadioGroup, RadioGroupItem } from "@popcan/ui"
import { useState } from "react"
import { backupsPhonePlanPut, type BackupPlace, type BackupPlan } from "../../api/api.gen"
import { t } from "../../i18n"
import { ask } from "../backups/ask"
import { Act, Dlg } from "../backups/bits"
import { PlacesField } from "../backups/plan"
import { PRESET } from "../backups/words"

const PRESETS = ["light", "full", "off"] as const
const HERE = "here"

export function PhonePlanDialog({
  plan,
  places,
  onSaved,
  onClose,
}: {
  plan: BackupPlan
  places: readonly BackupPlace[]
  onSaved: () => void
  onClose: () => void
}) {
  const [preset, setPreset] = useState(plan.preset)
  const [to, setTo] = useState<readonly string[]>(plan.places)
  const [busy, setBusy] = useState(false)
  const save = () => {
    setBusy(true)
    void ask(async () => {
      await backupsPhonePlanPut({
        preset,
        places: [...to],
        schedule: "",
        ...(preset === "own" ? { rules: plan.rules } : {}),
      })
      onSaved()
      onClose()
    }).then(() => setBusy(false))
  }
  return (
    <Dlg
      onClose={onClose}
      title={t("apps.phone.copies.plan.ask")}
      footer={
        <>
          <Act onClick={onClose}>{t("common.action.cancel")}</Act>
          <Act variant="neutral" loading={busy} onClick={save}>
            {t("common.action.save")}
          </Act>
        </>
      }
    >
      <RadioGroup
        aria-label={t("apps.phone.copies.plan.ask")}
        className="gap-3.5"
        value={preset}
        onValueChange={(v) => setPreset(PRESETS.find((p) => p === v) ?? preset)}
      >
        {PRESETS.map((id) => (
          <RadioGroupItem
            key={id}
            value={id}
            label={t(PRESET[id].name)}
            description={t(`apps.phone.copies.plan.${id}Text`)}
          />
        ))}
      </RadioGroup>
      <PlacesField
        places={places}
        to={to}
        fixed={HERE}
        hint={t("apps.phone.copies.plan.placesHint")}
        onChange={setTo}
      />
    </Dlg>
  )
}
