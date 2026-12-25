import { SettingsSelect } from "@popcan/ui"
import { attempt } from "../../lib/act"
import type { Settings } from "../../lib/settings"

export function Choice({
  s,
  k,
  label,
  options,
  onChange,
}: {
  s: Settings
  k: string
  label: string
  options: readonly (readonly [string, string])[]
  onChange?: (value: string) => void
}) {
  const value = s.get(k)
  const all = options.some(([v]) => v === value) || !value ? options : [[value, value] as const, ...options]
  return (
    <SettingsSelect
      label={label}
      value={value}
      disabled={!s.ready}
      onValueChange={(v) => (onChange ? onChange(v) : void attempt(() => s.put(k, v)))}
      options={all.map(([v, text]) => ({ value: v, label: text }))}
    />
  )
}
