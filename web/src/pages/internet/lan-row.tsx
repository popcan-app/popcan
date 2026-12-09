import { Field, Input, SettingsRow, SettingsSelect } from "@popcan/ui"
import { useState } from "react"
import { netLan, type SafetyView } from "../../api/api.gen"
import { t } from "../../i18n"
import { useQuery } from "../../lib/use-query"
import {
  customStart,
  lanDescription,
  lanMode,
  lanModeLabel,
  lanModes,
  parseSubnets,
  subnetsText,
  type LanMode,
} from "./lan-model"

export function LanRows({ safety, onSafety }: { safety: SafetyView; onSafety: (patch: Partial<SafetyView>) => void }) {
  const lan = useQuery(`net:lan:${safety.version}`, () => netLan(), 60_000)
  const saved = lanMode(safety)
  const [choosing, setChoosing] = useState(false)
  const mode: LanMode = choosing ? "custom" : saved
  const current = safety.lanSubnets ?? []
  const [draft, setDraft] = useState<string>()
  const text = draft ?? subnetsText(current)
  const parsed = parseSubnets(text)
  const error = parsed.invalid
    ? t("internetp.lan.subnets.invalid", { value: parsed.invalid })
    : parsed.tooMany
      ? t("internetp.lan.subnets.tooMany")
      : undefined
  const pick = (value: string) => {
    const next = lanModes.find((m) => m === value)
    if (!next || next === mode) return
    setDraft(undefined)
    if (next !== "custom") {
      setChoosing(false)
      onSafety({ lan: next })
      return
    }
    const start = customStart(current, lan.data)
    if (start.length === 0) {
      setChoosing(true)
      return
    }
    setChoosing(false)
    onSafety({ lan: "custom", lanSubnets: start })
  }
  const save = () => {
    if (draft === undefined || error || parsed.subnets.length === 0) return
    setDraft(undefined)
    setChoosing(false)
    onSafety({ lan: "custom", lanSubnets: parsed.subnets })
  }
  return (
    <>
      <SettingsRow label={t("internetp.lan.label")} description={lanDescription(mode, lan.data)}>
        <SettingsSelect
          label={t("internetp.lan.label")}
          value={mode}
          options={lanModes.map((m) => ({ value: m, label: lanModeLabel(m) }))}
          onValueChange={pick}
        />
      </SettingsRow>
      {mode === "custom" ? (
        <div className="px-3 pb-3">
          <Field label={t("internetp.lan.subnets.label")} description={t("internetp.lan.subnets.hint")} error={error}>
            <Input
              value={text}
              dir="ltr"
              spellCheck={false}
              autoComplete="off"
              maxLength={1200}
              className="font-mono"
              onChange={(e) => setDraft(e.currentTarget.value)}
              onBlur={save}
              onKeyDown={(e) => {
                if (e.key === "Enter") save()
              }}
            />
          </Field>
        </div>
      ) : null}
    </>
  )
}
