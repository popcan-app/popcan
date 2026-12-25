import { Button, Callout, Field, Input, RadioGroup, RadioGroupItem, Textarea } from "@popcan/ui"
import { Check, CircleX, Clock, TriangleAlert } from "lucide-react"
import { useState, type ReactNode } from "react"
import { t } from "../i18n"
import {
  answerRows,
  checkAnswer,
  type AskFieldView,
  type AskStatus,
  type Checked,
  type PaymentView,
  type Problem,
} from "./ask-model"

const MAX_VALUE = 1000

function choices(f: AskFieldView): readonly { value: string; label: string }[] | undefined {
  if (f.options?.length) return f.options.map((o) => ({ value: o, label: o }))
  if (f.kind !== "boolean") return undefined
  return [
    { value: "yes", label: t("cards.ask.yes") },
    { value: "no", label: t("cards.ask.no") },
  ]
}

function Control({ f, value, onChange }: { f: AskFieldView; value: string; onChange: (v: string) => void }) {
  const list = choices(f)
  if (list)
    return (
      <RadioGroup value={value} onValueChange={onChange}>
        {list.map((o) => (
          <RadioGroupItem key={o.value} value={o.value} label={<bdi>{o.label}</bdi>} />
        ))}
      </RadioGroup>
    )
  if (f.kind === "address")
    return (
      <Textarea
        dir="auto"
        rows={3}
        autoComplete="street-address"
        maxLength={MAX_VALUE}
        value={value}
        onChange={(e) => onChange(e.target.value)}
      />
    )
  const digits = f.kind === "integer" ? "numeric" : f.kind === "number" ? "decimal" : undefined
  return (
    <Input
      dir="auto"
      type={f.kind === "date" ? "date" : "text"}
      inputMode={digits}
      autoComplete="off"
      maxLength={MAX_VALUE}
      value={value}
      onChange={(e) => onChange(e.target.value)}
    />
  )
}

const problemText = (p: Problem | undefined) => p && (p === "missing" ? t("cards.ask.missing") : t("cards.ask.wrong"))

export interface AskFormProps {
  label: string
  fields: readonly AskFieldView[]
  busy: boolean
  onSubmit: (values: NonNullable<Checked["values"]>) => void
}

export interface AskFieldsProps {
  label: string
  fields: readonly AskFieldView[]
  busy: boolean
  given: Readonly<Record<string, string>>
  problems: Checked["problems"]
  onGive: (name: string, value: string) => void
}

export function AskFields({ label, fields, busy, given, problems, onGive }: AskFieldsProps) {
  return (
    <div role="group" aria-label={label} className="grid min-w-0 gap-4">
      {fields.map((f) => (
        <Field
          key={f.name}
          label={<bdi>{f.optional ? t("cards.ask.optional", { label: f.label }) : f.label}</bdi>}
          hideLabel={f.label === label}
          description={f.hint ? <bdi>{f.hint}</bdi> : undefined}
          disabled={busy}
          error={problemText(problems[f.name])}
        >
          <Control f={f} value={given[f.name] ?? ""} onChange={(v) => onGive(f.name, v)} />
        </Field>
      ))}
    </div>
  )
}

/** What is typed into a form and what is wrong with it. */
export function useAskForm(fields: readonly AskFieldView[]) {
  const [given, setGiven] = useState<Record<string, string>>({})
  const [problems, setProblems] = useState<Checked["problems"]>({})
  return {
    given,
    problems,
    onGive: (name: string, value: string) => setGiven((g) => ({ ...g, [name]: value })),
    check: () => {
      const c = checkAnswer(fields, given)
      setProblems(c.problems)
      return c.values
    },
  }
}

export interface AskFormProps {
  label: string
  fields: readonly AskFieldView[]
  busy: boolean
  onSubmit: (values: NonNullable<Checked["values"]>) => void
}

/** Not a form element: a client's sandbox may block forms. */
export function AskForm({ label, fields, busy, onSubmit }: AskFormProps) {
  const { check, ...form } = useAskForm(fields)
  const submit = () => {
    const values = check()
    if (values) onSubmit(values)
  }
  return (
    <div className="grid min-w-0 gap-3">
      <AskFields label={label} fields={fields} busy={busy} {...form} />
      <div>
        <Button variant="primary" loading={busy} onClick={submit}>
          {t("cards.ask.send")}
        </Button>
      </div>
    </div>
  )
}

/** What would be paid, from what the request is bound to and not from the agent's words. */
export function PaymentRows({ payment }: { payment: PaymentView }) {
  return (
    <div className="grid min-w-0 gap-2">
      <dl className="grid min-w-0 grid-cols-[auto_minmax(0,1fr)] items-baseline gap-x-4 gap-y-1">
        <dt className="text-sm text-muted-foreground">{t("cards.ask.pay.amount")}</dt>
        <dd className="min-w-0 text-end text-lg font-semibold tabular-nums">
          <bdi>{payment.amount ? `${payment.amount} ${payment.currency ?? ""}` : t("cards.ask.pay.unknown")}</bdi>
        </dd>
        {payment.to && (
          <>
            <dt className="text-sm text-muted-foreground">{t("cards.ask.pay.to")}</dt>
            <dd className="min-w-0 text-end text-sm font-medium [overflow-wrap:anywhere]">
              <bdi>{payment.to}</bdi>
            </dd>
          </>
        )}
      </dl>
      {!payment.amount && (
        <Callout tone="warn" icon={<TriangleAlert />}>
          {t("cards.ask.pay.unknownNote")}
        </Callout>
      )}
    </div>
  )
}

export function AnswerRows({ fields, answer }: { fields: readonly AskFieldView[]; answer: string }) {
  const rows = answerRows(fields, answer)
  if (!rows) return null
  return (
    <dl className="grid min-w-0 grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1 text-sm">
      {rows.map((r) => (
        <div key={r.name} className="contents">
          <dt dir="auto" className="max-w-40 text-muted-foreground [overflow-wrap:anywhere]">
            {r.label}
          </dt>
          <dd dir="auto" className="min-w-0 whitespace-pre-line [overflow-wrap:anywhere]">
            {typeof r.value === "string" ? r.value : t(r.value ? "cards.ask.yes" : "cards.ask.no")}
          </dd>
        </div>
      ))}
    </dl>
  )
}

export function AskOutcome({ status }: { status: AskStatus }) {
  const line: Partial<Record<AskStatus, [ReactNode, string]>> = {
    allowed: [<Check key="i" aria-hidden className="text-ok" />, t("cards.ask.allowed")],
    answered: [<Check key="i" aria-hidden className="text-ok" />, t("cards.ask.answered")],
    denied: [<CircleX key="i" aria-hidden className="text-danger" />, t("cards.ask.denied")],
    expired: [<Clock key="i" aria-hidden className="text-muted-foreground" />, t("cards.ask.expired")],
  }
  const [icon, text] = line[status] ?? []
  return (
    <p role="status" className="flex min-w-0 items-center gap-1.5 text-sm [&_svg]:size-4 [&_svg]:shrink-0">
      {icon}
      {text}
    </p>
  )
}
