import { Button, Callout, ChoiceRows, cn, Field, Input, Textarea } from "@popcan/ui"
import { Check, CircleX, Clock, TriangleAlert } from "lucide-react"
import { useRef, useState, type ReactNode, type RefObject } from "react"
import { t } from "../i18n"
import {
  answersAtOnce,
  checkAnswer,
  type AskFieldView,
  type AskOptionView,
  type AskStatus,
  type Checked,
  type Given,
  type OwnWords,
  type PaymentView,
  type Problem,
} from "./ask-model"

const MAX_VALUE = 1000
const OTHER = "\n"

type Values = NonNullable<Checked["values"]>

interface Choice extends Omit<AskOptionView, "label"> {
  value: string
  label: string
}

function choices(f: AskFieldView): readonly Choice[] | undefined {
  if (f.options?.length) return f.options.map((o) => ({ ...o, value: o.label }))
  if (f.kind !== "boolean") return undefined
  return [
    { value: "yes", label: t("cards.ask.yes") },
    { value: "no", label: t("cards.ask.no") },
  ]
}

export interface AskFieldsProps {
  label: string
  fields: readonly AskFieldView[]
  busy: boolean
  given: Given
  words: OwnWords
  problems: Checked["problems"]
  root: RefObject<HTMLDivElement | null>
  onGive: (name: string, value: string) => void
  onPick: (field: AskFieldView, value: string) => void
  onWords: (name: string, text: string) => void
}

function Options({
  f,
  list,
  busy,
  given,
  words,
  onPick,
  onWords,
}: { f: AskFieldView; list: readonly Choice[] } & Pick<
  AskFieldsProps,
  "busy" | "given" | "words" | "onPick" | "onWords"
>) {
  const raw = given[f.name] ?? []
  const picked = typeof raw === "string" ? [raw] : raw
  const own = f.own ? words[f.name] : undefined
  const rows = list.map((o) => ({
    value: o.value,
    label: <bdi>{o.label}</bdi>,
    note: o.note ? <bdi>{o.note}</bdi> : undefined,
    mark: o.best ? t("requests.answer.best") : undefined,
  }))
  if (f.own) rows.push({ value: OTHER, label: <>{t("requests.answer.other")}</>, note: undefined, mark: undefined })
  return (
    <div className="grid min-w-0 gap-3">
      <ChoiceRows
        several={f.several}
        options={rows}
        values={own === undefined ? picked : [...picked, OTHER]}
        disabled={busy}
        onPick={(value) => onPick(f, value)}
      />
      {own !== undefined && (
        <Field label={t("requests.answer.own")} disabled={busy}>
          <Textarea
            autoFocus
            dir="auto"
            rows={2}
            maxLength={MAX_VALUE}
            value={own}
            onChange={(e) => onWords(f.name, e.target.value)}
          />
        </Field>
      )}
    </div>
  )
}

function Typed({ f, value, onChange }: { f: AskFieldView; value: string; onChange: (v: string) => void }) {
  if (f.kind === "address" || (f.kind === "text" && f.own))
    return (
      <Textarea
        dir="auto"
        rows={f.kind === "address" ? 3 : 2}
        autoComplete={f.kind === "address" ? "street-address" : "off"}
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

export function AskFields({ label, fields, given, problems, root, onGive, ...rest }: AskFieldsProps) {
  const headed = fields.some((f) => f.own || choices(f))
  return (
    <div
      ref={root}
      role="group"
      aria-label={label}
      className={cn("grid min-w-0", headed && fields.length > 1 ? "gap-6" : "gap-4")}
    >
      {fields.map((f) => {
        const list = choices(f)
        const name = <bdi>{f.optional ? t("cards.ask.optional", { label: f.label }) : f.label}</bdi>
        const several = f.several ? t("requests.answer.several") : undefined
        return (
          <Field
            key={f.name}
            data-ask={f.name}
            label={headed ? <span className="text-base font-medium text-foreground">{name}</span> : name}
            hideLabel={f.label === label}
            description={
              f.hint || several ? (
                <>
                  {f.hint && <bdi className="block">{f.hint}</bdi>}
                  {several}
                </>
              ) : undefined
            }
            disabled={rest.busy}
            error={problemText(problems[f.name])}
          >
            {list ? (
              <Options f={f} list={list} given={given} {...rest} />
            ) : (
              <Typed f={f} value={String(given[f.name] ?? "")} onChange={(v) => onGive(f.name, v)} />
            )}
          </Field>
        )
      })}
    </div>
  )
}

const without = <V,>(all: Readonly<Record<string, V>>, name: string): Record<string, V> =>
  Object.fromEntries(Object.entries(all).filter(([key]) => key !== name))

/** The first control of a field that is missing or wrong. */
function focusOn(root: HTMLElement | null, name: string | undefined) {
  const field = [...(root?.querySelectorAll<HTMLElement>("[data-ask]") ?? [])].find((f) => f.dataset.ask === name)
  field?.querySelector<HTMLElement>("textarea, input, [tabindex='0']")?.focus()
}

/** What is given to a form and what is wrong with it. One question with one choice is answered by the press on it. */
export function useAskForm(fields: readonly AskFieldView[], onSubmit: (values: Values) => void) {
  const [given, setGiven] = useState<Given>({})
  const [words, setWords] = useState<OwnWords>({})
  const [problems, setProblems] = useState<Checked["problems"]>({})
  const root = useRef<HTMLDivElement>(null)
  const once = answersAtOnce(fields)
  const send = (all: Given, own: OwnWords) => {
    const c = checkAnswer(fields, all, own)
    setProblems(c.problems)
    if (c.values) onSubmit(c.values)
    else focusOn(root.current, fields.find((f) => c.problems[f.name])?.name)
  }
  const pick = (f: AskFieldView, value: string) => {
    setProblems((all) => without(all, f.name))
    if (value === OTHER) {
      const open = words[f.name] === undefined
      if (!f.several) setGiven((all) => without(all, f.name))
      setWords((all) => (open || !f.several ? { ...all, [f.name]: all[f.name] ?? "" } : without(all, f.name)))
      return
    }
    const before = given[f.name] ?? []
    const list = typeof before === "string" ? [before] : before
    const next = {
      ...given,
      [f.name]: !f.several ? value : list.includes(value) ? list.filter((v) => v !== value) : [...list, value],
    }
    setGiven(next)
    if (f.several) return
    const own = without(words, f.name)
    setWords(own)
    if (once) send(next, own)
  }
  const some =
    fields.some((f) => f.optional) ||
    Object.values(given).some((v) => (typeof v === "string" ? v.trim() !== "" : v.length > 0)) ||
    Object.values(words).some((v) => v.trim() !== "")
  return {
    form: {
      given,
      words,
      problems,
      root,
      onGive: (name: string, value: string) => setGiven((all) => ({ ...all, [name]: value })),
      onPick: pick,
      onWords: (name: string, text: string) => setWords((all) => ({ ...all, [name]: text })),
    },
    /** Without it a press on an option is the answer and there is nothing to send. */
    sends: !once || Object.keys(words).length > 0,
    ready: fields.length > 1 || some,
    submit: () => send(given, words),
  }
}

export interface AskFormProps {
  label: string
  fields: readonly AskFieldView[]
  busy: boolean
  onSubmit: (values: Values) => void
}

/** Not a form element: a client's sandbox may block forms. */
export function AskForm({ label, fields, busy, onSubmit }: AskFormProps) {
  const { form, sends, ready, submit } = useAskForm(fields, onSubmit)
  return (
    <div className="grid min-w-0 gap-3">
      <AskFields label={label} fields={fields} busy={busy} {...form} />
      {sends && (
        <div>
          <Button variant="primary" loading={busy} disabled={!ready} onClick={submit}>
            {t("cards.ask.send")}
          </Button>
        </div>
      )}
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
