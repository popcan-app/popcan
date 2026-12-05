import { CircleAlert, TriangleAlert } from "lucide-react"
import { useState, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { CopyField } from "../data-display/copy-field"
import { Field } from "../field"
import { Input } from "../input"
import { Select, SelectContent, SelectItem, SelectTrigger } from "../select"
import { CapabilityPicker } from "./capability-picker"
import { DeviceScopePicker, type DeviceScopeText, type ScopeDevice } from "./device-scope-picker"
import {
  checkNewToken,
  hasProblems,
  type CapabilityDef,
  type CapabilityGroupDef,
  type NewTokenProblems,
  type NewTokenValues,
} from "./settings"

export interface ExpiryOption {
  value: string
  label: string
}

export interface NewTokenErrors {
  name?: ReactNode
  capabilities?: ReactNode
  scope?: ReactNode
  expiry?: ReactNode
  form?: ReactNode
}

export interface CreatedToken {
  name: string
  secret: string
}

export interface NewTokenText {
  name: string
  namePlaceholder: string
  nameRequired: string
  nameTooLong: (max: number) => string
  capabilities: string
  capabilitiesDescription: string
  capabilitiesNone: string
  scope: string
  scopeNone: string
  expiry: string
  submit: string
  cancel: string
  createdTitle: (name: string) => string
  createdWarning: string
  secretLabel: string
  done: string
  risky: string
}

export const defaultNewTokenText: NewTokenText = {
  name: "Name",
  namePlaceholder: "home-automation",
  nameRequired: "Give the token a name.",
  nameTooLong: (max) => `Use at most ${max} characters.`,
  capabilities: "Capabilities",
  capabilitiesDescription: "The token can do only what you tick.",
  capabilitiesNone: "Choose at least one capability.",
  scope: "Devices",
  scopeNone: "Choose at least one device.",
  expiry: "Expires",
  submit: "Create token",
  cancel: "Cancel",
  createdTitle: (name) => `Token ${name} is ready`,
  createdWarning: "Copy it now. It is shown only once and cannot be shown again.",
  secretLabel: "Token",
  done: "Done",
  risky: "Risky",
}

export function emptyNewToken(expiryOptions: readonly ExpiryOption[]): NewTokenValues {
  return { name: "", capabilities: [], scope: { mode: "all" }, expiry: expiryOptions[0]?.value ?? "" }
}

function problemText(problems: NewTokenProblems, text: NewTokenText, nameMaxLength: number): NewTokenErrors {
  return {
    name:
      problems.name === "required"
        ? text.nameRequired
        : problems.name === "long"
          ? text.nameTooLong(nameMaxLength)
          : undefined,
    capabilities: problems.capabilities ? text.capabilitiesNone : undefined,
    scope: problems.scope ? text.scopeNone : undefined,
  }
}

export interface NewTokenProps extends Omit<ComponentProps<"form">, "onSubmit" | "children" | "defaultValue"> {
  capabilities: readonly CapabilityDef[]
  groups?: readonly CapabilityGroupDef[]
  devices: readonly ScopeDevice[]
  expiryOptions: readonly ExpiryOption[]
  value?: NewTokenValues
  defaultValue?: NewTokenValues
  onValueChange?: (values: NewTokenValues) => void
  onSubmit: (values: NewTokenValues) => void
  onCancel?: () => void
  errors?: NewTokenErrors
  pending?: boolean
  nameMaxLength?: number
  created?: CreatedToken | null
  onCopySecret?: (secret: string) => void
  secretCopied?: boolean
  onDone?: () => void
  text?: Partial<NewTokenText>
  scopeText?: Partial<DeviceScopeText>
}

function NewToken({
  capabilities,
  groups,
  devices,
  expiryOptions,
  value,
  defaultValue,
  onValueChange,
  onSubmit,
  onCancel,
  errors,
  pending = false,
  nameMaxLength = 64,
  created,
  onCopySecret,
  secretCopied = false,
  onDone,
  text: overrides,
  scopeText,
  className,
  ...props
}: NewTokenProps) {
  const text = { ...defaultNewTokenText, ...overrides }
  const [values, setValues] = useControllable(value, defaultValue ?? emptyNewToken(expiryOptions), onValueChange)
  const [attempted, setAttempted] = useState(false)
  const update = (patch: Partial<NewTokenValues>) => setValues({ ...values, ...patch })
  const problems = checkNewToken(values, nameMaxLength)
  const local = attempted ? problemText(problems, text, nameMaxLength) : {}
  const shown: NewTokenErrors = {
    name: errors?.name ?? local.name,
    capabilities: errors?.capabilities ?? local.capabilities,
    scope: errors?.scope ?? local.scope,
    expiry: errors?.expiry,
    form: errors?.form,
  }

  if (created) {
    return (
      <div data-slot="new-token" data-state="created" className={cn("grid min-w-0 gap-3", className)}>
        <div data-slot="new-token-announce" role="status" className="grid min-w-0 gap-3">
          <p className="min-w-0 text-sm font-medium [overflow-wrap:anywhere]" dir="auto">
            {text.createdTitle(created.name)}
          </p>
          <p
            data-slot="new-token-warning"
            className="flex min-w-0 items-start gap-1.5 rounded-lg bg-warn-soft p-2.5 text-sm text-warn [overflow-wrap:anywhere]"
          >
            <TriangleAlert aria-hidden className="mt-0.5 size-4 shrink-0" />
            <span className="min-w-0">{text.createdWarning}</span>
          </p>
        </div>
        <CopyField label={text.secretLabel} value={created.secret} onCopy={onCopySecret} copied={secretCopied} />
        {onDone && (
          <div className="flex min-w-0 justify-end">
            <Button variant="primary" onClick={onDone}>
              {text.done}
            </Button>
          </div>
        )}
      </div>
    )
  }

  return (
    <form
      data-slot="new-token"
      data-state="form"
      noValidate
      aria-busy={pending || undefined}
      className={cn("grid min-w-0 gap-4", className)}
      onSubmit={(event) => {
        event.preventDefault()
        if (pending) return
        setAttempted(true)
        if (!hasProblems(problems)) onSubmit(values)
      }}
      {...props}
    >
      <fieldset disabled={pending} className="m-0 grid min-w-0 gap-4 border-0 p-0">
        <Field label={text.name} error={shown.name} required>
          <Input
            name="name"
            autoComplete="off"
            spellCheck={false}
            maxLength={nameMaxLength}
            placeholder={text.namePlaceholder}
            value={values.name}
            onChange={(event) => update({ name: event.target.value })}
          />
        </Field>
        <CapabilityPicker
          label={text.capabilities}
          description={text.capabilitiesDescription}
          capabilities={capabilities}
          groups={groups}
          value={values.capabilities}
          onValueChange={(next) => update({ capabilities: next })}
          riskyLabel={text.risky}
          error={shown.capabilities}
        />
        <DeviceScopePicker
          label={text.scope}
          devices={devices}
          value={values.scope}
          onValueChange={(scope) => update({ scope })}
          error={shown.scope}
          text={scopeText}
        />
        {expiryOptions.length > 0 && (
          <Field label={text.expiry} error={shown.expiry}>
            <Select value={values.expiry} onValueChange={(expiry) => update({ expiry })}>
              <SelectTrigger />
              <SelectContent>
                {expiryOptions.map((option) => (
                  <SelectItem key={option.value} value={option.value}>
                    {option.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
        )}
      </fieldset>
      <div aria-live="polite" className="min-w-0 empty:hidden">
        {shown.form && (
          <p
            data-slot="new-token-error"
            className="flex min-w-0 items-start gap-1.5 rounded-lg bg-danger-soft p-2.5 text-sm text-danger [overflow-wrap:anywhere]"
          >
            <CircleAlert aria-hidden className="mt-0.5 size-4 shrink-0" />
            <span className="min-w-0">{shown.form}</span>
          </p>
        )}
      </div>
      <div className="flex min-w-0 flex-wrap justify-end gap-2">
        {onCancel && (
          <Button variant="ghost" disabled={pending} onClick={onCancel}>
            {text.cancel}
          </Button>
        )}
        <Button type="submit" variant="primary" loading={pending}>
          {text.submit}
        </Button>
      </div>
    </form>
  )
}

export { NewToken }
