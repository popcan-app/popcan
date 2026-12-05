import type { ReactNode } from "react"
import { Input } from "../input"
import { SettingsGroup, SettingsRow, type SettingsGroupProps } from "../settings/settings-layout"
import { SettingsSelect, type SettingsSelectOption } from "../settings/settings-select"
import { Switch } from "../switch"

export interface LineSettingsValue {
  label: string
  forwarding: boolean
  forwardTo: string
  voicemail: boolean
  sms: boolean
}

export interface LineSettingsLabels {
  number: string
  label: string
  forwarding: string
  forwardingDescription: string
  forwardTo: string
  voicemail: string
  voicemailDescription: string
  sms: string
  smsDescription: string
  noVoice: string
  noSms: string
}

export const defaultLineSettingsLabels: LineSettingsLabels = {
  number: "Number",
  label: "Name",
  forwarding: "Forward calls",
  forwardingDescription: "Ring another number or device too",
  forwardTo: "Forward to",
  voicemail: "Voicemail",
  voicemailDescription: "Transcribed on your server",
  sms: "SMS",
  smsDescription: "Receive and send text messages",
  noVoice: "This line has no voice",
  noSms: "This line has no SMS",
}

export interface LineSettingsProps extends Omit<SettingsGroupProps, "children" | "onChange"> {
  number: string
  value: LineSettingsValue
  onChange: (value: LineSettingsValue) => void
  forwardOptions: readonly (string | SettingsSelectOption)[]
  voiceAvailable?: boolean
  smsAvailable?: boolean
  labelError?: string
  labelMaxLength?: number
  disabled?: boolean
  children?: ReactNode
  labels?: Partial<LineSettingsLabels>
}

function LineSettings({
  number,
  value,
  onChange,
  forwardOptions,
  voiceAvailable = true,
  smsAvailable = true,
  labelError,
  labelMaxLength = 40,
  disabled = false,
  children,
  labels: labelOverrides,
  ...props
}: LineSettingsProps) {
  const labels = { ...defaultLineSettingsLabels, ...labelOverrides }
  const set = (patch: Partial<LineSettingsValue>) => onChange({ ...value, ...patch })
  return (
    <SettingsGroup data-slot="line-settings" {...props}>
      <SettingsRow label={labels.number}>
        <span dir="ltr" className="min-w-0 truncate font-mono text-sm tabular-nums" title={number}>
          {number}
        </span>
      </SettingsRow>
      <SettingsRow label={labels.label} description={labelError}>
        <Input
          aria-label={labels.label}
          aria-invalid={labelError ? true : undefined}
          value={value.label}
          maxLength={labelMaxLength}
          disabled={disabled}
          onChange={(event) => set({ label: event.currentTarget.value })}
          className="w-52 max-w-full"
          dir="auto"
        />
      </SettingsRow>
      <SettingsRow
        label={labels.forwarding}
        description={voiceAvailable ? labels.forwardingDescription : labels.noVoice}
      >
        {value.forwarding && voiceAvailable && (
          <SettingsSelect
            label={labels.forwardTo}
            value={value.forwardTo}
            options={forwardOptions}
            disabled={disabled}
            onValueChange={(forwardTo) => set({ forwardTo })}
          />
        )}
        <Switch
          aria-label={labels.forwarding}
          checked={value.forwarding && voiceAvailable}
          disabled={disabled || !voiceAvailable}
          onCheckedChange={(forwarding) => set({ forwarding })}
        />
      </SettingsRow>
      <SettingsRow label={labels.voicemail} description={voiceAvailable ? labels.voicemailDescription : labels.noVoice}>
        <Switch
          aria-label={labels.voicemail}
          checked={value.voicemail && voiceAvailable}
          disabled={disabled || !voiceAvailable}
          onCheckedChange={(voicemail) => set({ voicemail })}
        />
      </SettingsRow>
      <SettingsRow label={labels.sms} description={smsAvailable ? labels.smsDescription : labels.noSms}>
        <Switch
          aria-label={labels.sms}
          checked={value.sms && smsAvailable}
          disabled={disabled || !smsAvailable}
          onCheckedChange={(sms) => set({ sms })}
        />
      </SettingsRow>
      {children}
    </SettingsGroup>
  )
}

export { LineSettings }
