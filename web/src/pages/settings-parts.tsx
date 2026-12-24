import { Input, SegmentedControl, SegmentedControlItem, SettingsSelect, Switch } from "@popcan/ui"
import type { ReactNode } from "react"
import { attempt } from "../lib/act"
import type { Settings } from "../lib/settings"

export function Muted({ children }: { children: ReactNode }) {
  return <span className="min-w-0 text-sm text-muted-foreground">{children}</span>
}

export function Mono({ children }: { children: ReactNode }) {
  return <code className="min-w-0 font-mono text-xs [overflow-wrap:anywhere]">{children}</code>
}

export function TextSetting({
  s,
  k,
  label,
  placeholder,
}: {
  s: Settings
  k: string
  label: string
  placeholder?: string
}) {
  const value = s.get(k)
  return (
    <Input
      aria-label={label}
      key={value}
      defaultValue={value}
      placeholder={placeholder}
      disabled={!s.ready}
      dir="auto"
      className="w-60 max-w-full"
      onBlur={(e) => {
        const next = e.currentTarget.value.trim()
        if (next !== value) void attempt(() => s.put(k, next))
      }}
    />
  )
}

export function Toggle({
  s,
  k,
  label,
  disabled,
  onChange,
}: {
  s: Settings
  k: string
  label: string
  disabled?: boolean
  onChange?: (value: string) => void
}) {
  return (
    <Switch
      aria-label={label}
      checked={s.get(k) === "true"}
      disabled={!s.ready || disabled}
      onCheckedChange={(on) =>
        onChange ? onChange(on ? "true" : "false") : void attempt(() => s.put(k, on ? "true" : "false"))
      }
    />
  )
}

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

export function Seg({
  s,
  k,
  label,
  options,
}: {
  s: Settings
  k: string
  label: string
  options: readonly (readonly [string, string])[]
}) {
  return (
    <SegmentedControl aria-label={label} value={s.get(k)} onValueChange={(v) => v && void attempt(() => s.put(k, v))}>
      {options.map(([id, text]) => (
        <SegmentedControlItem key={id} value={id} disabled={!s.ready}>
          {text}
        </SegmentedControlItem>
      ))}
    </SegmentedControl>
  )
}
