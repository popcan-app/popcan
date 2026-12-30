import type { ServerApp, ServerAppFact, ServerAppSetup, ServerAppSetupOffer } from "../../api/api.gen"
import { t } from "../../i18n"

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

export const stateText = (s: ServerAppSetup) => (s.state === "none" ? "" : t(STATES[s.state]))
export const whyText = (s: ServerAppSetup) => (s.state === "stopped" && s.why ? t(WHYS[s.why]) : "")
export const cannotText = (s: ServerAppSetup) => (s.cannot ? t(CANNOTS[s.cannot]) : "")
export const factText = (f: ServerAppFact) => ({ what: t(FACTS[f.code]), is: t(IS[f.state]) })

/** The main button is the agent's way, but for the one case where there is none to press. */
export const agentFirst = (s: ServerAppSetup) => s.cannot !== "agent"

export function pressText(s: ServerAppSetup): string {
  if (s.state === "stopped") return t("serverapps.setup.goOn")
  if (s.kind === "further") return t("serverapps.setup.further")
  return s.state === "done" ? t("serverapps.setup.again") : t("serverapps.setup.start")
}

/** The words of the parts that `setup.tsx` and the strip over the chat are made of. */
export const setupWords = {
  without: () => t("serverapps.setup.without"),
  wish: () => t("serverapps.setup.wish"),
  wishHint: () => t("serverapps.setup.wishHint"),
  openChat: () => t("serverapps.setup.openChat"),
  openPage: () => t("serverapps.setup.openPage"),
  lookAtPlan: () => t("serverapps.setup.lookAtPlan"),
  toAgents: () => t("serverapps.setup.toAgents"),
  toRights: () => t("serverapps.setup.toRights"),
  strip: (title: string) => t("serverapps.setup.strip", { title }),
  facts: () => t("serverapps.setup.facts"),
  report: (agent: string) => t("serverapps.setup.reportBy", { agent }),
  offers: () => t("serverapps.setup.report.offers"),
}
