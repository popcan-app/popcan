import { Button, Callout, Checkbox, Field, IconButton, Input } from "@popcan/ui"
import { Check, CircleX, Clock, Eye, EyeOff, KeyRound, ShieldAlert } from "lucide-react"
import { useId, useRef, useState, type KeyboardEvent, type ReactNode, type RefObject } from "react"
import { t } from "../i18n"
import type { FieldKind, SignInAsked, SignInFieldView, SignInStatus } from "./sign-in-model"

const MAX_VALUE = 4096

function fieldLabel(f: SignInFieldView): string {
  const known: Record<FieldKind, string> = {
    login: t("cards.signin.field.login"),
    password: t("cards.signin.field.password"),
    code: t("cards.signin.field.code"),
    secret: f.name,
  }
  return known[f.kind]
}

function ValueInput({ field, label, busy }: { field: SignInFieldView; label: string; busy: boolean }) {
  const [shown, setShown] = useState(false)
  const hides = field.kind === "password" || field.kind === "secret"
  return (
    <Field label={<bdi>{label}</bdi>} disabled={busy}>
      <Input
        name={field.name}
        type={hides && !shown ? "password" : "text"}
        inputMode={field.kind === "code" ? "numeric" : undefined}
        autoComplete={field.kind === "code" ? "one-time-code" : "off"}
        autoCapitalize="none"
        autoCorrect="off"
        spellCheck={false}
        maxLength={MAX_VALUE}
        end={
          hides ? (
            <IconButton
              label={t(shown ? "cards.signin.hide" : "cards.signin.show", { field: label })}
              onClick={() => setShown(!shown)}
            >
              {shown ? <EyeOff aria-hidden /> : <Eye aria-hidden />}
            </IconButton>
          ) : undefined
        }
      />
    </Field>
  )
}

/** Who asks, for what and why. The reason is the agent's, so it stands as a quote under the agent's name. */
export function SignInHead({ asked }: { asked: SignInAsked }) {
  const place = asked.package || asked.site
  return (
    <div className="grid min-w-0 gap-2">
      <div className="grid min-w-0 gap-0.5">
        <h3 className="flex min-w-0 items-center gap-2 text-base font-semibold [&_svg]:size-4 [&_svg]:shrink-0">
          <KeyRound aria-hidden />
          <span dir="auto" className="min-w-0 [overflow-wrap:anywhere]">
            {t("cards.signin.title", { name: asked.label || place })}
          </span>
        </h3>
        <p className="min-w-0 font-mono text-xs text-muted-foreground [overflow-wrap:anywhere]">
          <bdi>{place}</bdi>
        </p>
      </div>
      {asked.reason && (
        <figure className="grid min-w-0 gap-0.5 text-sm">
          <figcaption className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
            <bdi>{t("cards.signin.asks", { who: asked.who || t("cards.signin.someone") })}</bdi>
          </figcaption>
          <blockquote
            dir="auto"
            className="min-w-0 border-s-2 border-border ps-2.5 whitespace-pre-line [overflow-wrap:anywhere]"
          >
            {asked.reason}
          </blockquote>
        </figure>
      )}
      {asked.changed && (
        <Callout tone="danger" icon={<ShieldAlert />}>
          {t("cards.signin.changed")}
        </Callout>
      )}
    </div>
  )
}

export function SignInOutcome({ status }: { status: SignInStatus }) {
  const line: Partial<Record<SignInStatus, [ReactNode, string]>> = {
    answered: [<Check key="i" aria-hidden className="text-ok" />, t("cards.signin.answered")],
    denied: [<CircleX key="i" aria-hidden className="text-danger" />, t("cards.signin.denied")],
    expired: [<Clock key="i" aria-hidden className="text-muted-foreground" />, t("cards.signin.expired")],
  }
  const [icon, text] = line[status] ?? []
  return (
    <p role="status" className="flex min-w-0 items-center gap-1.5 text-sm [&_svg]:size-4 [&_svg]:shrink-0">
      {icon}
      {text}
    </p>
  )
}

export function formValues(
  read: (name: string) => string | undefined,
  fields: readonly SignInFieldView[],
): Record<string, string> | undefined {
  const out: Record<string, string> = {}
  for (const f of fields) {
    const v = read(f.name) ?? ""
    if (v.trim() === "") return undefined
    out[f.name] = f.kind === "password" || f.kind === "secret" ? v : v.trim()
  }
  return out
}

export interface SignInFieldsProps {
  fields: readonly SignInFieldView[]
  busy: boolean
  group: RefObject<HTMLDivElement | null>
  onEnter: () => void
}

/** Not a form element: a client's sandbox may block forms, and a browser would offer to keep the password. */
export function SignInFields({ fields, busy, group, onEnter }: SignInFieldsProps) {
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key !== "Enter" || e.nativeEvent.isComposing || !(e.target instanceof HTMLInputElement)) return
    e.preventDefault()
    onEnter()
  }
  return (
    <div
      ref={group}
      role="group"
      aria-label={t("cards.signin.submit")}
      onKeyDown={onKeyDown}
      className="grid min-w-0 gap-3"
    >
      {fields.map((f) => (
        <ValueInput key={f.name} field={f} label={fieldLabel(f)} busy={busy} />
      ))}
    </div>
  )
}

/** What stands in the fields now, or nothing while one of them is empty. It is read once and never kept. */
export function typedValues(group: RefObject<HTMLDivElement | null>, fields: readonly SignInFieldView[]) {
  const inputs = [...(group.current?.querySelectorAll("input") ?? [])]
  return formValues((name) => inputs.find((i) => i.name === name)?.value, fields)
}

/** A code is used up at once, so there is nothing to keep of it. */
export const canSave = (fields: readonly SignInFieldView[]): boolean => fields.some((f) => f.kind !== "code")

export function SaveChoice({
  label,
  note,
  checked,
  busy,
  onChange,
}: {
  label: string
  note: string
  checked: boolean
  busy: boolean
  onChange: (next: boolean) => void
}) {
  const id = useId()
  return (
    <label
      htmlFor={id}
      className="flex min-w-0 cursor-pointer items-start gap-2.5 text-sm max-md:min-h-11 max-md:items-center"
    >
      <Checkbox
        id={id}
        checked={checked}
        disabled={busy}
        onCheckedChange={(next) => onChange(next === true)}
        className="mt-px"
      />
      <span className="grid min-w-0">
        <span>{label}</span>
        {note && <span className="text-xs text-muted-foreground">{note}</span>}
      </span>
    </label>
  )
}

export interface SignInFormProps {
  fields: readonly SignInFieldView[]
  busy: boolean
  error?: string
  note: string
  onSubmit: (values: Record<string, string>, save: boolean) => void
  onDeny: () => void
}

export function SignInForm({ fields, busy, error, note, onSubmit, onDeny }: SignInFormProps) {
  const [missing, setMissing] = useState(false)
  const [save, setSave] = useState(false)
  const group = useRef<HTMLDivElement>(null)
  const submit = () => {
    if (busy) return
    const values = typedValues(group, fields)
    setMissing(!values)
    if (values) onSubmit(values, save)
  }
  const problem = missing ? t("cards.signin.missing") : error
  return (
    <div className="grid min-w-0 gap-3">
      <SignInFields fields={fields} busy={busy} group={group} onEnter={submit} />
      {!save && <p className="min-w-0 text-xs text-muted-foreground">{note}</p>}
      {canSave(fields) && (
        <SaveChoice
          label={t("cards.signin.save")}
          note={t("cards.signin.saveNote")}
          checked={save}
          busy={busy}
          onChange={setSave}
        />
      )}
      {problem && (
        <p role="alert" dir="auto" className="min-w-0 text-sm text-danger [overflow-wrap:anywhere]">
          {problem}
        </p>
      )}
      <div className="flex min-w-0 flex-wrap gap-2">
        <Button variant="primary" loading={busy} onClick={submit}>
          {t("cards.signin.submit")}
        </Button>
        <Button disabled={busy} onClick={onDeny}>
          {t("cards.signin.deny")}
        </Button>
      </div>
    </div>
  )
}
