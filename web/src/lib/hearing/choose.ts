import type { SpeechAsset, SpeechBuild, SpeechDeviceModel, VoicePlace } from "../../api/api.gen"
import { crashed, type Kept } from "./memory"
import type { Place, Use } from "./types"
import type { Tongue } from "./worker-engine"

export const WHOLE_MS = 300
export const LIVE_MS = 150
export const LIVE_CORES = 4
/** Up to here the language is what makes it slow, beyond it the device. */
const NEAR_MS = 2 * WHOLE_MS

/** What this browser says about itself. */
export interface Browser {
  /** The page may keep files, compare them and run the program. */
  able: boolean
  handset: boolean
  saving: boolean
  cores: number
  version: string
}

/** What one device needs to hear one set of languages. */
export interface Kit {
  worker: SpeechAsset
  program: SpeechBuild
  speech: SpeechAsset
  guess?: SpeechAsset
  model: SpeechDeviceModel
  tongue: Tongue
  languages: string[]
  /** Model and program. */
  key: string
}

export type Why = "device" | "chosen" | "here" | "key" | "slow" | "language" | "several" | "files" | "phone" | "other"

export interface Choice {
  place: Place
  live: boolean
  why: Why
  languages?: string[]
  kit?: Kit
}

/** The files for a language, or for all the owner has. Nothing when they need more than one model. */
export function kitOf(
  offer: VoicePlace,
  runs: (b: SpeechBuild) => boolean,
  language?: string,
): Kit | "several" | undefined {
  const program = offer.programs.find(runs)
  const speech = offer.models.find((m) => m.kind === "speech")?.files[0]
  const guess = offer.models.find((m) => m.kind === "language")?.files[0]
  const all = offer.models.filter((m) => m.kind === "recognizer" && m.clip && m.files.length > 0)
  if (!offer.worker || !program || !speech || all.length === 0) return undefined
  const codes = language ? [language] : [...new Set(all.flatMap((m) => m.languages?.map((l) => l.code) ?? []))]
  const model = all.find((m) => codes.every((c) => m.languages?.some((l) => l.code === c)))
  if (!model) return language ? undefined : "several"
  const known = model.languages!.filter((l) => codes.includes(l.code)).flatMap((l) => l.codes)
  if (known.length > 1 && !guess) return undefined
  return {
    worker: offer.worker,
    program,
    speech,
    guess,
    model,
    tongue: known.length === 1 ? { language: known[0] } : { among: known },
    languages: codes,
    key: `${model.files[0]!.sha256}.${program.sha256}`,
  }
}

export const filesOf = (k: Kit): SpeechAsset[] => [
  k.program,
  k.speech,
  ...(k.guess ? [k.guess] : []),
  ...k.model.files,
  k.model.clip!,
]

export const trialKey = (k: Kit, b: Browser): string => `${k.key}.${b.version}`

/** Whether the files may come now, without another word of the owner. */
export function mayFetch(k: Kept, b: Browser, offer: VoicePlace): boolean {
  if (k.setting === "server" || !b.able) return false
  if (k.setting === "device") return true
  if (offer.here || b.saving) return false
  return b.handset ? k.pressed : k.used
}

const server = (why: Why, languages?: string[]): Choice => ({ place: "server", live: false, why, languages })

export function choose({
  offer,
  kit,
  whole,
  stuck = false,
  kept,
  browser,
  use,
  day,
}: {
  offer: VoicePlace | undefined
  kit: Kit | "several" | undefined
  /** Whether all files are here. */
  whole: boolean
  /** Whether this browser could not get or keep them a moment ago. */
  stuck?: boolean
  kept: Kept
  browser: Browser
  use: Use
  day: string
}): Choice {
  const forced = kept.setting === "device"
  if (!offer) return server("other")
  const permit = offer.uses[use]
  if (permit.reason === "key") return server("key")
  if (kept.setting === "server") return server("chosen")
  if (!permit.device && !(forced && permit.reason === "here"))
    return server(permit.reason === "here" ? "here" : "other")
  if (!browser.able) return server("other")
  if (kit === "several") return server("several")
  if (!kit || crashed(kept, kit.key)) return server("other")
  if (browser.handset && !forced && !kept.pressed) return server("phone")
  if (browser.saving && !forced) return server("other")
  if (!whole) return server(!stuck && mayFetch(kept, browser, offer) ? "files" : "other")
  const trial = kept.trials[trialKey(kit, browser)]
  if (trial && !trial.right) return server("other")
  if (!forced) {
    if (kept.slow === day) return server("slow")
    if (!trial) return server("other")
    if (trial.ms > NEAR_MS) return server("slow")
    if (trial.ms > WHOLE_MS) return server("language", kit.languages)
  }
  const live = trial !== undefined && trial.ms <= LIVE_MS && browser.cores >= LIVE_CORES && kept.slow !== day
  return { place: "device", live, why: "device", kit }
}
