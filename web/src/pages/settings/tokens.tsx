import { Field } from "@popcan/ui"
import { t } from "../../i18n"
import type { TokenMode } from "./model"
import { ChooseField } from "./quiet"

export const tokenModes = () => [
  { value: "lite", label: t("settings.access.mode.lite") },
  { value: "dev", label: t("settings.access.mode.dev") },
]

export function modeHint(mode: TokenMode, mcp = true): string {
  if (mode === "dev") return t("settings.access.mode.devHint")
  return mcp ? t("settings.access.mode.liteHint") : t("settings.access.mode.liteApiHint")
}

/** The mode of a key that is being made. */
export function NewTokenMode({
  mode,
  mcp,
  disabled,
  onChange,
}: {
  mode: TokenMode
  mcp: boolean
  disabled?: boolean
  onChange: (mode: TokenMode) => void
}) {
  return (
    <Field label={t("settings.access.mode.title")} description={modeHint(mode, mcp)}>
      <ChooseField
        label={t("settings.access.mode.title")}
        value={mode}
        disabled={disabled}
        options={tokenModes()}
        onValueChange={(v) => onChange(modeOf(v))}
      />
    </Field>
  )
}

export const modeOf = (value: string): TokenMode => (value === "dev" ? "dev" : "lite")
