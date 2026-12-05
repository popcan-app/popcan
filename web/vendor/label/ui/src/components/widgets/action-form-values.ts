export interface ActionFieldBase {
  name: string
  label: string
  description?: string
  required?: boolean
  disabled?: boolean
}

export interface ActionTextField extends ActionFieldBase {
  kind: "text"
  placeholder?: string
  maxLength?: number
  multiline?: boolean
}

export interface ActionNumberField extends ActionFieldBase {
  kind: "number"
  min?: number
  max?: number
  step?: number
  unit?: string
}

export interface ActionSelectOption {
  value: string
  label: string
}

export interface ActionSelectField extends ActionFieldBase {
  kind: "select"
  options: readonly ActionSelectOption[]
}

export interface ActionSwitchField extends ActionFieldBase {
  kind: "switch"
}

export type ActionField = ActionTextField | ActionNumberField | ActionSelectField | ActionSwitchField

export type ActionValue = string | boolean

export type ActionValues = Readonly<Record<string, ActionValue>>

export const maxActionFields = 24
export const maxSelectOptions = 6

const reservedNames = new Set(["__proto__", "constructor", "prototype"])

export function boundedFields(fields: readonly ActionField[]): ActionField[] {
  const seen = new Set<string>()
  const out: ActionField[] = []
  for (const field of fields) {
    if (out.length >= maxActionFields) break
    if (!field.name || field.name.length > 64 || reservedNames.has(field.name) || seen.has(field.name)) continue
    seen.add(field.name)
    out.push(field.kind === "select" ? { ...field, options: field.options.slice(0, maxSelectOptions) } : field)
  }
  return out
}

function emptyValue(field: ActionField): ActionValue {
  if (field.kind === "switch") return false
  if (field.kind === "select") return field.options[0]?.value ?? ""
  return ""
}

function fits(field: ActionField, value: ActionValue | undefined): value is ActionValue {
  if (value === undefined) return false
  if (field.kind === "switch") return typeof value === "boolean"
  if (typeof value !== "string") return false
  if (field.kind === "select") return field.options.some((option) => option.value === value)
  return true
}

export function initialActionValues(fields: readonly ActionField[], defaults: ActionValues = {}): ActionValues {
  const out: Record<string, ActionValue> = {}
  for (const field of boundedFields(fields)) {
    const given = Object.hasOwn(defaults, field.name) ? defaults[field.name] : undefined
    out[field.name] = fits(field, given) ? given : emptyValue(field)
  }
  return out
}

export function parseActionNumber(raw: string): number | null {
  const text = raw.trim()
  if (text === "" || text.length > 32) return null
  const value = Number(text)
  return Number.isFinite(value) ? value : null
}

export type ActionOutput = Readonly<Record<string, string | number | boolean | null>>

export function actionOutput(fields: readonly ActionField[], values: ActionValues): ActionOutput {
  const out: Record<string, string | number | boolean | null> = {}
  const current = initialActionValues(fields, values)
  for (const field of boundedFields(fields)) {
    const value = current[field.name] ?? emptyValue(field)
    if (field.kind === "number") out[field.name] = typeof value === "string" ? parseActionNumber(value) : null
    else out[field.name] = value
  }
  return out
}
