import type {
  AgentConnectionCreateRequest,
  Device,
  PhoneDownload,
  Setting,
  SetupPhone,
  SetupProgress,
} from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { t, type MessageKey } from "../../i18n"
import type { Profile } from "../../lib/a11y-profiles"
import { bytes } from "../../lib/format"

export const STEPS = [
  "welcome",
  "you",
  "languages",
  "access",
  "services",
  "power",
  "backups",
  "agent",
  "allow",
  "stash",
  "done",
] as const
export type StepId = (typeof STEPS)[number]
export type ServerStep = SetupProgress["steps"][number]["step"]
export type Answer = NonNullable<SetupProgress["steps"][number]["answer"]>

export const HOST_COMMAND = "sh popcan-main/host/setup.sh"

export const stepName = (step: StepId): string => t(`setup.step.${step}`)

export const isServerStep = (step: StepId): step is ServerStep =>
  step !== "welcome" && step !== "you" && step !== "power" && step !== "done"

export const setupPath = (step: StepId): string => `/setup?step=${step}`

/** The step an address names, if the owner can stand on it. */
export function stepOf(location: string): StepId | undefined {
  const asked = new URLSearchParams(location.split("?")[1] ?? "").get("step")
  return STEPS.find((s) => s === asked && s !== "welcome" && s !== "you")
}

export const openSteps = (p: SetupProgress): ServerStep[] => p.steps.filter((s) => !s.done).map((s) => s.step)

export const answerOf = (p: SetupProgress | undefined): Answer | undefined =>
  p?.steps.find((s) => s.step === "agent")?.answer

/** Whether the owner was never asked about an agent and turned none on in Settings, so that none can work yet. */
export const unasked = (p: SetupProgress | undefined, settings: ReadonlyMap<string, Setting>): boolean =>
  settings.get("agent.enabled")?.value !== "true" &&
  p?.steps.some((s) => s.step === "agent" && s.doneAt === undefined) === true

/** Which step follows the one the owner leaves: the phone after the services, then whatever is still open. */
export function nextStep(left: StepId, p: SetupProgress): StepId {
  if (left === "services") return "power"
  const open = openSteps(p)
  return STEPS.slice(STEPS.indexOf(left) + 1).find((s) => isServerStep(s) && open.includes(s)) ?? "done"
}

export function isStepDone(step: StepId, p: SetupProgress | undefined): boolean {
  if (step === "welcome" || step === "you") return p !== undefined
  if (step === "power") return p !== undefined && !p.phone.off
  return p?.steps.find((s) => s.step === step)?.done === true
}

export type PhoneView =
  | "off"
  | "on"
  | "getting"
  | "slow"
  | "unpacking"
  | "starting"
  | "waking"
  | "failed"
  | "space"
  | "host"
  | "fault"

const SLOW_MS = 20_000

/** What the owner is told about the phone. A download that runs counts before any reason it failed for earlier. */
export function phoneView(
  phone: SetupPhone | undefined,
  device: Pick<Device, "state"> | undefined,
  /** How long this page has seen the download stand still */
  stillMs: number,
): PhoneView {
  if (!phone) return "starting"
  if (phone.ready) return "on"
  if (phone.off) return "off"
  if (phone.code === "host") return "host"
  const { download } = phone
  if (download?.state === "failed" && download.code === "signature") return "fault"
  if (download?.state === "failed") return download.code === "space" ? "space" : "failed"
  if (download?.unpacking) return "unpacking"
  if (download) return stillMs > SLOW_MS ? "slow" : "getting"
  if (phone.code === "download") return "failed"
  if (phone.code === "space") return "space"
  if (phone.code && phone.code !== "silent") return "fault"
  return device?.state === "running" ? "waking" : "starting"
}

export const isStuck = (view: PhoneView): boolean =>
  view === "failed" || view === "space" || view === "host" || view === "fault"

/** How much of the parts named so far is here. */
export function downloaded(d: PhoneDownload | undefined): number {
  if (!d?.total) return 0
  return Math.min(100, Math.max(0, Math.floor((d.bytes / d.total) * 100)))
}

export const downloadSize = (d: PhoneDownload): string =>
  d.total
    ? t("setup.power.size", { done: bytes(d.bytes), total: bytes(d.total) })
    : t("setup.power.sizeUnknown", { done: bytes(d.bytes) })

export interface Look {
  large: boolean
  contrast: boolean
  still: boolean
}

export const PLAIN: Look = { large: false, contrast: false, still: false }

const PROFILE_LOOK: Record<Profile, readonly (keyof Look)[]> = {
  largeText: ["large", "contrast"],
  screenReader: [],
  switch: ["large", "still"],
  voice: ["large"],
}

/** How Popcan looks with these answers, beside what the owner chose under Display. */
export function lookOf(profiles: readonly Profile[], own: Partial<Look>): Look {
  const wanted = new Set(profiles.flatMap((p) => PROFILE_LOOK[p]))
  const value = (key: keyof Look) => own[key] ?? wanted.has(key)
  return { large: value("large"), contrast: value("contrast"), still: value("still") }
}

/** Whether these answers list Popcan on the phone as an accessibility service. */
export const isListed = (profiles: readonly Profile[]): boolean => profiles.some((p) => p !== "largeText")

export type Changes = readonly (readonly [key: string, value: string])[]

export const lookChanges = (look: Look): Changes => [
  ["a11y.density", look.large ? "large" : "comfortable"],
  ["a11y.contrast", look.contrast ? "more" : "system"],
  ["a11y.reduceMotion", look.still ? "on" : "system"],
]

export function accessChanges(profiles: readonly Profile[], look: Look): Changes {
  const listed = isListed(profiles)
  return [
    ["a11y.mode", listed ? "on" : "off"],
    ["a11y.reading", listed ? "visible" : "hidden"],
    ["a11y.view", profiles.includes("screenReader") ? "text" : "video"],
    ...lookChanges(look),
  ]
}

/** Choices from Settings that the setup does not offer and leaves alone while the owner asks for nothing bigger. */
const FINER: Readonly<Record<string, readonly [plain: string, own: string]>> = {
  "a11y.density": ["comfortable", "compact"],
  "a11y.contrast": ["system", "standard"],
}

/** What is not set like this yet. */
export const missingChanges = (changes: Changes, settings: ReadonlyMap<string, Setting>): Changes =>
  changes.filter(([key, value]) => {
    const now = settings.get(key)?.value
    return now !== value && !(FINER[key]?.[0] === value && FINER[key][1] === now)
  })

export type AgentKind = "key" | "app" | "none"
export type ProviderId = Exclude<Answer, "app" | "none">
export const PROVIDERS: readonly ProviderId[] = ["anthropic", "openai", "gemini", "compatible"]

export const providerName = (p: ProviderId): string =>
  p === "compatible" ? t("setup.agent.own") : t(`agentp.provider.${p}`)

export interface AgentDraft {
  kind: AgentKind
  provider: ProviderId
  keys: Partial<Record<ProviderId, string>>
  address: string
  model: string
}

export const draftOfAnswer = (answer: Answer | undefined): AgentDraft => ({
  kind: answer === "app" || answer === "none" ? answer : "key",
  provider: PROVIDERS.find((p) => p === answer) ?? "anthropic",
  keys: {},
  address: "",
  model: "",
})

export const answerOfDraft = (d: AgentDraft): Answer => (d.kind === "key" ? d.provider : d.kind)

/** The connection to make, or nothing when the owner left it for later. */
export function connectionOf(d: AgentDraft): AgentConnectionCreateRequest | undefined {
  if (d.kind !== "key") return undefined
  const apiKey = d.keys[d.provider]?.trim() || undefined
  const name = providerName(d.provider)
  if (d.provider !== "compatible") return apiKey ? { name, provider: d.provider, apiKey } : undefined
  const baseUrl = d.address.trim()
  return baseUrl ? { name, provider: d.provider, baseUrl, apiKey, model: d.model.trim() || undefined } : undefined
}

const REFUSED: Readonly<Record<string, MessageKey>> = {
  "key-refused": "setup.agent.refused",
  "model-needed": "setup.agent.needModel",
  "provider-busy": "setup.agent.busy",
}

export function connectionProblem(e: unknown, provider: ProviderId): string {
  const key = REFUSED[codeOf(e) ?? ""] ?? "setup.agent.failed"
  return t(key, { provider: providerName(provider) })
}

/** What stays off while these steps are open. */
export function staysOff(open: readonly ServerStep[]): MessageKey {
  const phone = open.includes("services")
  const agents = open.includes("agent")
  if (phone) return agents ? "setup.ready.off.phoneAgents" : "setup.ready.off.phone"
  return agents ? "setup.ready.off.agents" : "setup.ready.off.none"
}

export const gib = (mib: number): string => bytes(mib * 1024 * 1024)
