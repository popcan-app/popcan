import { Field, Input } from "@popcan/ui"
import { useState } from "react"
import { t } from "../../i18n"
import { ErrorLine, useAct } from "../../lib/act"
import type { Settings } from "../../lib/settings"
import { Dlg, DlgActions } from "../settings/quiet"
import { APPS_ORIGIN } from "./review"

const FORM = "server-apps-address"
const nothing = () => undefined

/** The address below which every app has its own name, for a domain of the owner's own. */
export function AddressDialog({ s, onClose }: { s: Settings; onClose: () => void }) {
  const [value, setValue] = useState(s.get(APPS_ORIGIN))
  const { busy, error, act } = useAct(nothing)
  const save = () => {
    const next = value.trim().replace(/\/+$/, "")
    act("save", () => (next ? s.put(APPS_ORIGIN, next) : s.reset(APPS_ORIGIN)).then(onClose))
  }
  return (
    <Dlg
      onClose={onClose}
      title={t("serverapps.area.address")}
      description={t("serverapps.area.addressHint")}
      footer={<DlgActions onCancel={onClose} form={FORM} label={t("common.action.save")} busy={busy !== undefined} />}
    >
      <form
        id={FORM}
        className="grid gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          save()
        }}
      >
        <Field label={t("serverapps.area.addressLabel")}>
          <Input
            type="url"
            dir="ltr"
            autoComplete="off"
            value={value}
            placeholder="https://apps.example.com"
            onChange={(e) => setValue(e.target.value)}
          />
        </Field>
        <ErrorLine text={error} />
      </form>
    </Dlg>
  )
}
