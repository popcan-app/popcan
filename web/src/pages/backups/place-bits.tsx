import { Callout, Checkbox, Field, Input, Progress } from "@popcan/ui"
import { useState } from "react"
import type { BackupPhoneToo, BackupPlaceTest } from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { copy } from "../../lib/act"
import { bytes } from "../../lib/format"
import { Act } from "./bits"
import { TEST_STEP, troubleText, type PlaceKind } from "./words"

export function Failed({ test, title, kind }: { test: BackupPlaceTest; title: string; kind: PlaceKind }) {
  return (
    <Callout tone="danger" role="alert" title={title}>
      {test.step ? <span className="block font-medium">{t(TEST_STEP[test.step])}</span> : null}
      {troubleText(test.error ?? "failed", kind)}
    </Callout>
  )
}

export const Testing = ({ label = "backups.places.testing" }: { label?: MessageKey }) => (
  <div role="status" className="grid gap-2">
    <p className="text-sm">{t(label)}</p>
    <Progress value={null} label={t(label)} className="h-1.5" />
  </div>
)

export const PhoneToo = ({
  asks,
  on,
  onChange,
}: {
  asks: BackupPhoneToo
  on: boolean
  onChange: (on: boolean) => void
}) => (
  <Field
    layout="choice"
    label={t("backups.places.phone")}
    description={
      asks.bytes ? t("backups.places.phoneSize", { size: bytes(asks.bytes) }) : t("backups.places.phoneHint")
    }
  >
    <Checkbox checked={on} onCheckedChange={(next) => onChange(next === true)} />
  </Field>
)

export const PlaceName = ({
  value,
  wrong,
  onChange,
}: {
  value: string
  wrong: boolean
  onChange: (name: string) => void
}) => (
  <Field label={t("backups.places.name")} error={wrong ? t("backups.places.wrong") : undefined}>
    <Input
      name="name"
      dir="auto"
      autoComplete="off"
      spellCheck={false}
      className="max-md:min-h-11"
      value={value}
      onChange={(e) => onChange(e.target.value)}
    />
  </Field>
)

/** A code to type somewhere else, large enough to read from another screen. */
export function BigCode({ code, label }: { code: string; label: string }) {
  const [copied, setCopied] = useState(false)
  return (
    <div
      role="group"
      aria-label={label}
      className="flex min-w-0 items-center gap-2 rounded-xl bg-hover py-3 ps-4 pe-1.5"
    >
      <code
        dir="ltr"
        translate="no"
        className="min-w-0 flex-1 font-mono text-2xl font-medium tracking-wider select-all [overflow-wrap:anywhere]"
      >
        {code}
      </code>
      <Act className="bg-transparent" onClick={() => copy(code, () => setCopied(true))}>
        {t(copied ? "backups.key.show.copied" : "common.action.copy")}
      </Act>
    </div>
  )
}
