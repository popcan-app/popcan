import type { AgreementOverview, AgreementView, Setting, SetupProgress } from "../../api/api.gen"
import type { Profile } from "../../lib/a11y-profiles"
import { presetChanges } from "../settings/agent-policy-model"
import {
  answerOf,
  answerOfDraft,
  draftOfAnswer,
  isStepDone,
  lookOf,
  PLAIN,
  type AgentDraft,
  type Answer,
  type Look,
} from "./model"

export type Service = AgreementView["service"]

/** Everything answered on this page and not sent yet. */
export interface Draft {
  name: string
  password: string
  profiles: readonly Profile[]
  own: Partial<Look>
  accessTouched: boolean
  services: Record<Service, boolean>
  /** Agreements read and accepted here, by service and version */
  read: Partial<Record<Service, number>>
  agent: AgentDraft
  /** The answer the rules of the apps were accepted for */
  rulesFor?: Answer
  /** Nothing while the owner has answers of their own */
  ask?: boolean
  askTouched: boolean
  traffic: boolean
  grants: boolean
  stash: boolean
}

export const BLANK: Draft = {
  name: "",
  password: "",
  profiles: [],
  own: {},
  accessTouched: false,
  services: { microg: true, store: true },
  read: {},
  agent: draftOfAnswer(undefined),
  ask: true,
  askTouched: false,
  traffic: true,
  grants: true,
  stash: false,
}

type Values = ReadonlyMap<string, Setting>

const LOOKS = ["large", "contrast", "still"] as const

/** The answers that fit how Popcan looks now, and the rest as choices of its own. */
export function accessOf(settings: Values): Pick<Draft, "profiles" | "own"> {
  const is = (key: string, value: string) => settings.get(key)?.value === value
  const look: Look = {
    large: is("a11y.density", "large"),
    contrast: is("a11y.contrast", "more"),
    still: is("a11y.reduceMotion", "on"),
  }
  const listed = is("a11y.mode", "on") && is("a11y.reading", "visible")
  const profiles: Profile[] = []
  if (look.large && look.contrast) profiles.push("largeText")
  if (listed && is("a11y.view", "text")) profiles.push("screenReader")
  if (listed && look.large) profiles.push(look.still ? "switch" : "voice")
  const wanted = lookOf(profiles, {})
  return { profiles, own: Object.fromEntries(LOOKS.filter((k) => look[k] !== wanted[k]).map((k) => [k, look[k]])) }
}

const consentGiven = (o: AgreementOverview, id: "apps" | "stash"): boolean =>
  o.consents.some((c) => c.id === id && !c.pending)

/** The answers this server already has, for an owner who comes back. */
export function draftOf(p: SetupProgress, settings: Values, agreements: AgreementOverview): Draft {
  const answer = answerOf(p)
  const on = (service: Service) => {
    const view = agreements.services.find((s) => s.service === service)
    return view?.acceptedAt === undefined && !isStepDone("services", p) ? true : view?.on === true
  }
  const preset = (["ask", "alone"] as const).find((id) => presetChanges(settings, id).length === 0)
  const ask = preset ? preset === "ask" : isStepDone("allow", p) ? undefined : true
  return {
    ...BLANK,
    ...accessOf(settings),
    services: { microg: on("microg"), store: on("store") },
    agent: draftOfAnswer(answer),
    rulesFor: consentGiven(agreements, "apps") ? answer : undefined,
    ask,
    traffic: settings.get("network.mitm")?.value !== "false",
    grants: settings.get("apps.grantAll")?.value !== "false",
    stash: consentGiven(agreements, "stash"),
  }
}

export const hasRead = (d: Draft, v: AgreementView): boolean =>
  v.acceptedVersion === v.version || d.read[v.service] === v.version

/** The texts to show before this step can be left, in their order. */
export const unread = (d: Draft, services: readonly AgreementView[]): AgreementView[] =>
  services.filter((v) => d.services[v.service] && !hasRead(d, v))

export const rulesRead = (d: Draft): boolean => d.agent.kind === "none" || d.rulesFor === answerOfDraft(d.agent)

export const lookOfDraft = (d: Draft | undefined): Look => (d ? lookOf(d.profiles, d.own) : PLAIN)
