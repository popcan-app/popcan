import { Field, Input } from "@popcan/ui"
import { useId, useState } from "react"
import { machinesRename } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { Dlg, DlgActions } from "../settings/quiet"
import { NAME_MAX, said } from "./model"

export const nameFits = (name: string): boolean => {
  const text = name.trim()
  return Array.from(text).length <= NAME_MAX && /[\p{L}\p{N}]/u.test(text)
}

export function NameField({ label, value, onChange }: { label: string; value: string; onChange: (v: string) => void }) {
  return (
    <Field
      label={label}
      description={t("machines.one.name.hint")}
      error={value !== "" && !nameFits(value) ? t("machines.one.name.wrong") : undefined}
    >
      <Input value={value} dir="auto" maxLength={80} autoComplete="off" onChange={(e) => onChange(e.target.value)} />
    </Field>
  )
}

export const rename = (machine: string, name: string): Promise<boolean> =>
  attempt(() => said(() => machinesRename({ machine }, { name: name.trim() })))

export function NameDialog({
  machine,
  name,
  onClose,
  onDone,
}: {
  machine: string
  name: string
  onClose: () => void
  onDone: () => void
}) {
  const [value, setValue] = useState(name)
  const [busy, setBusy] = useState(false)
  const form = useId()
  const save = async () => {
    setBusy(true)
    const ok = await rename(machine, value)
    setBusy(false)
    if (!ok) return
    onDone()
    onClose()
  }
  return (
    <Dlg
      onClose={onClose}
      title={t("machines.one.name.dialog")}
      footer={
        <DlgActions
          onCancel={onClose}
          label={t("common.action.save")}
          form={form}
          busy={busy}
          disabled={!nameFits(value)}
        />
      }
    >
      <form
        id={form}
        onSubmit={(e) => {
          e.preventDefault()
          if (nameFits(value)) void save()
        }}
      >
        <NameField label={t("machines.one.name.label")} value={value} onChange={setValue} />
      </form>
    </Dlg>
  )
}
