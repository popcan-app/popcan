import { Input, SegmentedControl, SegmentedControlItem, SettingsSelect, Switch } from "@popcan/ui"
import { useState, type ReactNode } from "react"
import { attempt, ErrorLine } from "../../lib/act"
import type { Settings } from "../../lib/settings"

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
  problem,
}: {
  s: Settings
  k: string
  label: string
  placeholder?: string
  /** Says why a value cannot be saved. Such a value stays in the field. */
  problem?: (value: string) => string | undefined
}) {
  const value = s.get(k)
  const [refused, setRefused] = useState<string>()
  const input = (
    <Input
      aria-label={label}
      key={value}
      defaultValue={value}
      placeholder={placeholder}
      disabled={!s.ready}
      dir="auto"
      className="w-60 max-w-full"
      aria-invalid={refused ? true : undefined}
      onBlur={(e) => {
        const next = e.currentTarget.value.trim()
        const why = next === value ? undefined : problem?.(next)
        setRefused(why)
        if (next !== value && !why) void attempt(() => s.put(k, next))
      }}
    />
  )
  if (!problem) return input
  return (
    <span className="grid w-60 max-w-full min-w-0 gap-1">
      {input}
      <ErrorLine text={refused} />
    </span>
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
