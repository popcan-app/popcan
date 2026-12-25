import type { Setting } from "../../api/api.gen"
import type { MessageKey } from "../../i18n"

export interface Question {
  key: string
  label: MessageKey
  description: MessageKey
  answers: readonly { value: string; label: MessageKey }[]
}

const never = { value: "never", label: "approvals.answer.never" } as const
const ask = { value: "ask", label: "approvals.answer.ask" } as const
const yes = { value: "yes", label: "approvals.answer.yes" } as const

export const WORK = "agents.work"
export const SEND = "agents.send"
export const SPEND = "agents.spend"

export const QUESTIONS: readonly Question[] = [
  {
    key: "agents.read",
    label: "approvals.read.label",
    description: "approvals.read.description",
    answers: [
      { value: "nothing", label: "approvals.read.nothing" },
      { value: "codes", label: "approvals.read.codes" },
      { value: "all", label: "approvals.read.all" },
    ],
  },
  {
    key: "agents.phone",
    label: "approvals.phone.label",
    description: "approvals.phone.description",
    answers: [{ value: "look", label: "approvals.phone.look" }, yes],
  },
  {
    key: "agents.signIn",
    label: "approvals.signIn.label",
    description: "approvals.signIn.description",
    answers: [never, ask, { value: "saved", label: "approvals.signIn.saved" }],
  },
  {
    key: SEND,
    label: "approvals.send.label",
    description: "approvals.send.answerDescription",
    answers: [never, ask, { value: "limit", label: "approvals.send.limit" }],
  },
  {
    key: SPEND,
    label: "approvals.spend.label",
    description: "approvals.spend.description",
    answers: [never, ask, { value: "limit", label: "approvals.spend.limit" }],
  },
  {
    key: "agents.delete",
    label: "approvals.delete.label",
    description: "approvals.delete.description",
    answers: [never, ask, yes],
  },
]

export type Preset = "ask" | "alone"

const PRESETS: Record<Preset, Readonly<Record<string, string>>> = {
  ask: {
    "agents.read": "codes",
    "agents.phone": "yes",
    "agents.signIn": "ask",
    [SEND]: "ask",
    [SPEND]: "ask",
    "agents.delete": "ask",
  },
  alone: {
    "agents.read": "codes",
    "agents.phone": "yes",
    "agents.signIn": "saved",
    "agents.smsDay": "5",
    "agents.mailDay": "20",
    [SEND]: "limit",
    [SPEND]: "ask",
    "agents.delete": "yes",
  },
}

export type Change = readonly [key: string, value: string]

export type Answers = (key: string) => string

/** What a set of ready answers changes, leaving out what is set already. */
export function presetChanges(answers: Answers, preset: Preset): Change[] {
  return Object.entries(PRESETS[preset]).filter(([k, v]) => answers(k) !== v)
}

/** The set the present answers are, or undefined for a mix of the owner's own. */
export const presetOf = (answers: Answers): Preset | undefined =>
  (["ask", "alone"] as const).find((p) => presetChanges(answers, p).length === 0)

/** How the steps of an agent that no question names go: they wait unless agents both send and delete on their own. */
export function stepsLabel(settings: ReadonlyMap<string, Setting>): MessageKey {
  const alone = settings.get(SEND)?.value === "limit" && settings.get("agents.delete")?.value === "yes"
  return alone ? "approvals.preset.alone" : "approvals.preset.ask"
}

/** Whether a day limit is a number. For the whole server it is never empty. */
export const parseDayLimit = (text: string): string | undefined => {
  const s = text.trim()
  return /^\d{1,6}$/.test(s) && Number(s) <= 100_000 ? String(Number(s)) : undefined
}
