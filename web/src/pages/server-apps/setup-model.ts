import type {
  ChatItem,
  ServerApp,
  ServerAppCheck,
  ServerAppDetail,
  ServerAppFact,
  ServerAppSetup,
  ServerAppSetupOffer,
} from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { faultsOf } from "./model"
import { asksNothing } from "./shop-model"

type Cannot = NonNullable<ServerAppSetup["cannot"]>
type Why = NonNullable<ServerAppSetup["why"]>

const STATES = {
  working: "serverapps.setup.state.working",
  waits: "serverapps.setup.state.waits",
  stopped: "serverapps.setup.state.stopped",
  done: "serverapps.setup.state.done",
} as const satisfies Record<Exclude<ServerAppSetup["state"], "none">, string>

const WHYS = {
  owner: "serverapps.setup.why.owner",
  budget: "serverapps.setup.why.budget",
  steps: "serverapps.setup.why.steps",
  rounds: "serverapps.setup.why.rounds",
  error: "serverapps.setup.why.error",
} as const satisfies Record<Why, string>

const CANNOTS = {
  agent: "serverapps.setup.cannot.agent",
  rights: "serverapps.setup.cannot.rights",
  budget: "serverapps.setup.cannot.budget",
  full: "serverapps.setup.cannot.full",
  kept: "serverapps.setup.cannot.kept",
  secure: "serverapps.setup.cannot.secure",
  broken: "serverapps.setup.cannot.broken",
} as const satisfies Record<Cannot, string>

const FACTS = {
  runs: "serverapps.setup.fact.runs",
  door: "serverapps.setup.fact.door",
  secure: "serverapps.setup.fact.secure",
  owned: "serverapps.setup.fact.owned",
  signin: "serverapps.setup.fact.signin",
  frame: "serverapps.setup.fact.frame",
  copy: "serverapps.setup.fact.copy",
  trial: "serverapps.setup.fact.trial",
} as const satisfies Record<ServerAppFact["code"], string>

const IS = {
  works: "serverapps.setup.is.works",
  likely: "serverapps.setup.is.likely",
  fails: "serverapps.setup.is.fails",
  unknown: "serverapps.setup.is.unknown",
  off: "serverapps.setup.is.off",
} as const satisfies Record<ServerAppFact["state"], string>

/** Where the plain state would say too little or the wrong thing. */
function factIs({ code, state, why }: ServerAppFact): string {
  if (code === "signin" && (state === "off" || (state === "unknown" && !why))) return t("serverapps.setup.is.yourself")
  if (code === "frame" && (state === "off" || state === "fails")) return t("serverapps.setup.is.tab")
  if (code === "door" && why === "open-paths") return t("serverapps.setup.is.openPaths")
  if (code === "owned" && why === "known") return t("serverapps.setup.is.known")
  return t(IS[state])
}

const TOLD = {
  "go-on": "serverapps.setup.told.goOn",
  runs: "serverapps.setup.told.runs",
  failed: "serverapps.setup.told.failed",
  refused: "serverapps.setup.told.refused",
  copied: "serverapps.setup.told.copied",
} as const satisfies Record<NonNullable<ChatItem["said"]>, string>

/** What Popcan told the agent of a setup, in words for the owner. */
export const toldText = (it: ChatItem) => (it.said ? t(TOLD[it.said]) : (it.text ?? ""))

export const LISTS = [
  ["works", "serverapps.setup.report.works"],
  ["fails", "serverapps.setup.report.fails"],
  ["left", "serverapps.setup.report.left"],
] as const

export const offerText = (kind: ServerAppSetupOffer["kind"]) =>
  ({
    widget: t("serverapps.setup.offer.widget"),
    service: t("serverapps.setup.offer.service"),
    connection: t("serverapps.setup.offer.connection"),
  })[kind]

/** What a press on an offer writes into the box of a new chat: never a word of the agent. */
export const offerTask = (kind: ServerAppSetupOffer["kind"], { title }: Pick<ServerApp, "title">) =>
  ({
    widget: t("serverapps.setup.task.widget", { title }),
    service: t("serverapps.setup.task.service", { title }),
    connection: t("serverapps.setup.task.connection", { title }),
  })[kind]

const STEPS: Readonly<Record<string, MessageKey>> = {
  server_apps: "serverapps.setup.step.apps",
  server_app_look: "serverapps.setup.step.look",
  server_app_check: "serverapps.setup.step.check",
  server_app_draft: "serverapps.setup.step.draft",
  server_app_apply: "serverapps.setup.step.apply",
  server_app_log: "serverapps.setup.step.log",
  server_app_signin: "serverapps.setup.step.signin",
  server_app_backup: "serverapps.setup.step.backup",
  server_app_report: "serverapps.setup.step.report",
  http_fetch: "serverapps.setup.step.read",
  ask_owner: "serverapps.setup.step.ask",
}

/** Agents from outside put the name of the server before that of a tool. */
const bare = (tool: string) => tool.split("__").at(-1) ?? tool

export function stepText(tool: string): string {
  const key = STEPS[bare(tool)]
  return key ? t(key) : tool
}

export const isReport = (tool: { name: string; status: string }) =>
  tool.status === "ok" && bare(tool.name) === "server_app_report"

export const isGoing = (s: ServerAppSetup) => s.state === "working" || s.state === "waits"

const isCannot = (code: string | undefined): code is Cannot => code !== undefined && Object.hasOwn(CANNOTS, code)

/** Why the server did not begin, in the words the page has for it. */
export const refusedText = (code: string | undefined) => (isCannot(code) ? t(CANNOTS[code]) : undefined)

/** Whether one press in the chat is enough: nothing to type, to choose or to tick. */
export function isPlainYes(detail: ServerAppDetail, check: ServerAppCheck, hash: string): boolean {
  const { plan } = check
  if (!plan || plan.hash !== hash || detail.plan !== "" || detail.state === "removed") return false
  if (faultsOf(check).length > 0 || (plan.wishes.length > 0 && detail.checked !== "checked")) return false
  return asksNothing({ ...check, plan: { ...plan, wishes: [] } })
}

export const stateText = (s: ServerAppSetup) => (s.state === "none" ? "" : t(STATES[s.state]))
export const whyText = (s: ServerAppSetup) => (s.state === "stopped" && s.why ? t(WHYS[s.why]) : "")
export const cannotText = (s: ServerAppSetup) => (s.cannot ? t(CANNOTS[s.cannot]) : "")
export const factText = (f: ServerAppFact) => ({ what: t(FACTS[f.code]), is: factIs(f) })

/** The main button is the agent's way, but for the one case where there is none to press. */
export const agentFirst = (s: ServerAppSetup) => s.cannot !== "agent"

export function pressText(s: ServerAppSetup): string {
  if (s.state === "stopped") return t("serverapps.setup.goOn")
  if (s.kind === "further") return t("serverapps.setup.further")
  return s.state === "done" ? t("serverapps.setup.again") : t("serverapps.setup.start")
}

/** The words of the parts that `setup.tsx` and the strip over the chat are made of. */
export const setupWords = {
  does: (s: ServerAppSetup) => t(s.kind === "further" ? "serverapps.setup.doesFurther" : "serverapps.setup.does"),
  without: () => t("serverapps.setup.without"),
  wish: () => t("serverapps.setup.wish"),
  wishHint: () => t("serverapps.setup.wishHint"),
  openChat: () => t("serverapps.setup.openChat"),
  openPage: () => t("serverapps.setup.openPage"),
  lookAtPlan: () => t("serverapps.setup.lookAtPlan"),
  toAgents: () => t("serverapps.setup.toAgents"),
  toRights: () => t("serverapps.setup.toRights"),
  strip: (title: string) => t("serverapps.setup.strip", { title }),
  guide: () => t("serverapps.setup.guide"),
  facts: () => t("serverapps.setup.facts"),
  report: (agent: string) => t("serverapps.setup.reportBy", { agent }),
  offers: () => t("serverapps.setup.report.offers"),
}
