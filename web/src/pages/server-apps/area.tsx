import { Field, Input } from "@popcan/ui"
import { useState } from "react"
import { t } from "../../i18n"
import { ErrorLine, useAct } from "../../lib/act"
import type { Settings } from "../../lib/settings"
import { Act, Dlg, DlgActions, Group, Row } from "../settings/quiet"
import { APPS_ORIGIN } from "./review"
import { ServerAppsFlip } from "./switch"

const FORM = "server-apps-address"
const nothing = () => undefined

function AddressDialog({ s, onClose }: { s: Settings; onClose: () => void }) {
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

/** What holds for all apps on the server. */
export function Area({ s }: { s: Settings }) {
  const [editing, setEditing] = useState(false)
  const address = s.get(APPS_ORIGIN)
  return (
    <>
      <Group title={t("serverapps.area.address")}>
        <Row
          label={address ? <bdi dir="ltr">{address}</bdi> : t("serverapps.area.addressNone")}
          hint={t(address ? "serverapps.area.addressHint" : "serverapps.area.addressLocal")}
        >
          <Act disabled={!s.ready} onClick={() => setEditing(true)}>
            {t("serverapps.area.change")}
          </Act>
        </Row>
      </Group>
      <Group title={t("serverapps.area.always")}>
        <Row label={<span className="font-normal">{t("serverapps.area.alwaysData")}</span>} />
        <Row label={<span className="font-normal">{t("serverapps.area.alwaysPhone")}</span>} />
        <Row label={<span className="font-normal">{t("serverapps.area.alwaysAgents")}</span>} />
      </Group>
      <ServerAppsFlip s={s} />
      {editing && <AddressDialog s={s} onClose={() => setEditing(false)} />}
    </>
  )
}
