import { isRecord } from "./card-props"
import { webLink } from "./sign-in-model"

export const FIELD_KINDS = ["choice", "size", "text", "address", "date", "number", "integer", "boolean"] as const
export type AskFieldKind = (typeof FIELD_KINDS)[number]
export type AskKind = "question" | "confirm" | "pay"
export type AskStatus = "pending" | "allowed" | "answered" | "denied" | "expired"

export interface AskOptionView {
  label: string
  note?: string
  best?: boolean
}

export interface AskFieldView {
  name: string
  kind: AskFieldKind
  label: string
  hint?: string
  options?: readonly AskOptionView[]
  min?: number
  max?: number
  optional?: boolean
  /** More than one option may be chosen */
  several?: boolean
  /** The owner's own words are an answer too */
  own?: boolean
}

export interface PaymentView {
  amount?: string
  currency?: string
  to?: string
}

export interface AskCardData {
  id: string
  kind: AskKind
  status: AskStatus
  title: string
  who: string
  text: string
  options: readonly string[]
  fields: readonly AskFieldView[]
  payment?: PaymentView
  /** Unix seconds. */
  expiresAt: number
  link: string
}

export type Problem = "missing" | "wrong"

const META = "app.popcan/ask"
const KINDS: readonly AskKind[] = ["question", "confirm", "pay"]
const STATUSES: readonly AskStatus[] = ["pending", "allowed", "answered", "denied", "expired"]
const MAX_FIELDS = 12
const MAX_OPTIONS = 30
const MAX_TEXT = 1000
const NUMBER = /^-?\d{1,15}(?:\.\d{1,10})?$/
const DATE = /^\d{4}-\d{2}-\d{2}$/

/** The one field of a question that is not a form. */
export const PLAIN = "answer"

/** The key of words that answer all questions of a card at once. */
const WHOLE = "_said"

const text = (v: unknown, max: number) => (typeof v === "string" && v.length <= max ? v : "")
const number = (v: unknown) => (typeof v === "number" && Number.isFinite(v) ? v : undefined)

function readOptions(raw: unknown): string[] | undefined {
  if (raw === undefined) return []
  if (!Array.isArray(raw) || raw.length > MAX_OPTIONS) return undefined
  const out = raw.map((o) => text(o, 800)).filter((o) => o !== "")
  return out.length === raw.length && new Set(out).size === out.length ? out : undefined
}

function readFieldOptions(raw: unknown): AskOptionView[] | undefined {
  if (raw === undefined) return []
  if (!Array.isArray(raw)) return undefined
  const labels = readOptions(raw.map((o: unknown) => (isRecord(o) ? o.label : o)))
  return labels?.map((label, i) => {
    const o: unknown = raw[i]
    return isRecord(o) ? { label, note: text(o.note, 800), best: o.best === true } : { label }
  })
}

function readField(raw: unknown): AskFieldView | undefined {
  if (!isRecord(raw)) return undefined
  const name = text(raw.name, 64)
  const kind = FIELD_KINDS.find((k) => k === raw.kind)
  const options = readFieldOptions(raw.options)
  if (!name || !kind || !options || (kind === "choice" && options.length === 0)) return undefined
  return {
    name,
    kind,
    options,
    label: text(raw.label, 480) || name,
    hint: text(raw.hint, 1200),
    min: number(raw.min),
    max: number(raw.max),
    optional: raw.optional === true,
    several: raw.several === true && options.length > 0,
    own: raw.own === true,
  }
}

function readPayment(raw: unknown): PaymentView | undefined {
  if (!isRecord(raw)) return undefined
  const amount = text(raw.amount, 20)
  const currency = text(raw.currency, 3)
  const known = NUMBER.test(amount) && currency.length === 3
  return { amount: known ? amount : "", currency: known ? currency : "", to: text(raw.to, 800) }
}

export function readAsk(raw: unknown): AskCardData | undefined {
  if (!isRecord(raw) || !Array.isArray(raw.fields) || raw.fields.length > MAX_FIELDS) return undefined
  const fields: AskFieldView[] = []
  for (const f of raw.fields as unknown[]) {
    const field = readField(f)
    if (!field || fields.some((x) => x.name === field.name)) return undefined
    fields.push(field)
  }
  const id = text(raw.id, 64)
  const kind = KINDS.find((k) => k === raw.kind)
  const status = STATUSES.find((s) => s === raw.status)
  const title = text(raw.title, 800)
  const options = readOptions(raw.options)
  const payment = readPayment(raw.payment)
  if (!id || !kind || !status || !title || !options || (kind === "pay" && !payment)) return undefined
  return {
    id,
    kind,
    status,
    title,
    options,
    fields,
    payment: kind === "pay" ? payment : undefined,
    who: text(raw.who, 320),
    text: text(raw.text, 16_000),
    expiresAt: number(raw.expiresAt) ?? 0,
    link: webLink(raw.link),
  }
}

/** The card's right to answer. It travels beside the answer, where a client's model does not read it. */
export function askCode(meta: Readonly<Record<string, unknown>> | undefined): string {
  const m = meta?.[META]
  return isRecord(m) ? text(m.code, 64) : ""
}

/** The Inbox item of a request, which the panel can read itself. */
export function inboxItemOf(link: string): string | undefined {
  return /\/inbox\/(inb_[A-Za-z0-9_-]{1,60})$/.exec(link)?.[1]
}

function valueOf(f: AskFieldView, given: string): string | number | boolean | undefined {
  if (f.options?.length) return f.options.some((o) => o.label === given) ? given : undefined
  if (f.kind === "boolean") return given === "yes" ? true : given === "no" ? false : undefined
  if (f.kind === "number" || f.kind === "integer") {
    const n = Number(given.trim())
    const fits = NUMBER.test(given.trim()) && (f.kind === "number" || Number.isInteger(n))
    return fits && n >= (f.min ?? n) && n <= (f.max ?? n) ? n : undefined
  }
  if (f.kind === "date") return DATE.test(given) && !Number.isNaN(Date.parse(given)) ? given : undefined
  return given.trim().length <= MAX_TEXT ? given.trim() : undefined
}

export type AskValue = string | number | boolean | readonly string[]

/** What is typed or picked for each field; the picked ones of a field with several are a list. */
export type Given = Readonly<Record<string, string | readonly string[]>>

/** The owner's own words for a field with options, there as soon as "Something else" is chosen. */
export type OwnWords = Readonly<Record<string, string>>

export interface Checked {
  values?: Record<string, AskValue>
  problems: Readonly<Record<string, Problem>>
}

function severalOf(f: AskFieldView, picked: readonly string[], own: string | undefined): readonly string[] | undefined {
  if (picked.some((p) => valueOf(f, p) === undefined) || (own?.length ?? 0) > MAX_TEXT) return undefined
  return own ? [...picked.filter((p) => p !== own), own] : picked
}

export function checkAnswer(fields: readonly AskFieldView[], given: Given, words: OwnWords = {}): Checked {
  const problems: Record<string, Problem> = {}
  const values: Record<string, AskValue> = {}
  for (const f of fields) {
    const raw = given[f.name] ?? ""
    const own = f.own ? words[f.name]?.trim() : undefined
    const list = typeof raw === "string" ? [raw].filter((v) => v.trim() !== "") : raw
    if (own === "" || (list.length === 0 && !own)) {
      if (!f.optional || own === "") problems[f.name] = "missing"
      continue
    }
    const v = f.several
      ? severalOf(f, list, own)
      : own === undefined
        ? valueOf(f, list[0] ?? "")
        : own.length <= MAX_TEXT
          ? own
          : undefined
    if (v === undefined) problems[f.name] = "wrong"
    else values[f.name] = v
  }
  return Object.keys(problems).length > 0 ? { problems } : { problems, values }
}

/** Whether one press on an option is the whole answer. */
export const answersAtOnce = (fields: readonly AskFieldView[]): boolean => {
  const [f] = fields
  return fields.length === 1 && !f?.several && (Boolean(f?.options?.length) || f?.kind === "boolean")
}

/** What a text written in the chat answers, or nothing where the question takes no words of the owner's own. */
export function wordsAsAnswer(
  q: { options: readonly string[]; fields: readonly AskFieldView[]; allowText: boolean },
  said: string,
): string | undefined {
  const { fields } = q
  const [f] = fields
  if (!f) return q.options.length === 0 || q.allowText ? said : undefined
  if (fields.length > 1) return fields.every((x) => x.own) ? JSON.stringify({ [WHOLE]: said }) : undefined
  if (f.own) return JSON.stringify({ [f.name]: f.several ? [said] : said })
  return !f.options?.length && (f.kind === "text" || f.kind === "address")
    ? JSON.stringify({ [f.name]: said })
    : undefined
}

/** Every question is a form; one with options or free text has a single field. */
export function formOf(q: {
  title: string
  options: readonly string[]
  fields: readonly AskFieldView[]
  allowText?: boolean
}): readonly AskFieldView[] {
  if (q.fields.length > 0) return q.fields
  return [
    {
      name: PLAIN,
      kind: q.options.length > 0 ? "choice" : "text",
      label: q.title,
      options: q.options.map((label) => ({ label })),
      own: q.allowText === true && q.options.length > 0,
    },
  ]
}

export function answerText(q: { fields: readonly AskFieldView[] }, values: Readonly<Record<string, AskValue>>): string {
  return q.fields.length > 0 ? JSON.stringify(values) : String(values[PLAIN] ?? "")
}

export interface AnswerRow {
  name: string
  /** Empty for words that answer the whole card */
  label: string
  value: string | boolean
}

/** An answered form as label and value, from what the server stored. */
export function answerRows(fields: readonly AskFieldView[], stored: string): readonly AnswerRow[] | undefined {
  let raw: unknown
  try {
    raw = JSON.parse(stored)
  } catch {
    return undefined
  }
  if (!isRecord(raw)) return undefined
  const got = raw
  const said = got[WHOLE]
  if (typeof said === "string") return [{ name: WHOLE, label: "", value: said }]
  return fields.flatMap((f) => {
    const v = got[f.name]
    if (typeof v === "boolean" || typeof v === "string") return [{ name: f.name, label: f.label, value: v }]
    if (Array.isArray(v)) {
      const all = v.filter((one) => typeof one === "string")
      return all.length > 0 ? [{ name: f.name, label: f.label, value: all.join(", ") }] : []
    }
    return typeof v === "number" ? [{ name: f.name, label: f.label, value: String(v) }] : []
  })
}

/** What the owner answered while the agent's call still waited, from the text that call returned. */
export function answersInOutput(tool: { name: string; output?: string }): readonly (readonly [string, string])[] {
  if (!tool.name.endsWith("ask_owner") || !tool.output) return []
  let raw: unknown
  try {
    raw = JSON.parse(tool.output)
  } catch {
    return []
  }
  if (!isRecord(raw) || raw.status !== "answered") return []
  if (typeof raw.said === "string") return [["", raw.said]]
  if (!Array.isArray(raw.answers)) return []
  return raw.answers.flatMap((a: unknown) => {
    if (!isRecord(a) || typeof a.question !== "string") return []
    const list = (Array.isArray(a.answer) ? a.answer : [a.answer]) as unknown[]
    const given = list.filter((v) => ["string", "number", "boolean"].includes(typeof v)).map(String)
    return given.length > 0 ? [[a.question, given.join(", ")] as const] : []
  })
}
