import type {
  SpeechChoice,
  SpeechJob,
  SpeechLanguage,
  SpeechLanguageDetail,
  SpeechPlanned,
  SpeechVoice,
} from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { locale, t, type MessageKey } from "../../i18n"
import { bytes } from "../../lib/format"

const OFTEN = ["en", "es", "de", "fr", "pt", "pl", "uk", "ru"]
const NORWEGIAN = new Set(["nb", "nn"])

const plain = (text: string) => text.normalize("NFD").replaceAll(/\p{M}/gu, "").toLowerCase().trim()

const names = (type: "language" | "region") => new Intl.DisplayNames([locale], { type, fallback: "none" })
const languages = names("language")
const regions = names("region")
const list = new Intl.ListFormat(locale)

const nameIn = (of: Intl.DisplayNames, code: string): string | undefined => {
  try {
    return of.of(code)
  } catch {
    return undefined
  }
}

export const namesOf = (codes: readonly string[]): string =>
  list.format(codes.map((code) => nameIn(languages, code) ?? code))

export const regionOf = (code: string | undefined): string => (code ? (nameIn(regions, code) ?? code) : "")

/** The languages whose name begins with the words asked for come first. */
export function findLanguages<T extends Pick<SpeechLanguage, "name" | "native">>(
  all: readonly T[],
  query: string,
): T[] {
  const wanted = plain(query)
  const texts = (l: T) => [plain(l.name), plain(l.native)]
  return all
    .filter((l) => texts(l).some((x) => x.includes(wanted)))
    .toSorted(
      (a, b) => Number(texts(b).some((x) => x.startsWith(wanted))) - Number(texts(a).some((x) => x.startsWith(wanted))),
    )
}

/** What to offer before the owner has searched: the languages of the browser, then those many people speak. */
export function nearLanguages(all: readonly SpeechLanguage[], browser: readonly string[], most: number) {
  const codes = browser.map((tag) => tag.split("-")[0]!.toLowerCase()).map((c) => (NORWEGIAN.has(c) ? "no" : c))
  return [...new Set([...codes, ...OFTEN])].flatMap((c) => all.find((l) => l.code === c) ?? []).slice(0, most)
}

export function lacks(l: Pick<SpeechLanguage, "understood" | "spoken">): string {
  if (l.understood && l.spoken) return ""
  return t(l.understood ? "speech.languages.onlyHears" : "speech.languages.onlySpeaks")
}

/** The line under a language's own name: how the panel calls it, and which half is missing. */
export function underName(l: Pick<SpeechLanguage, "name" | "native" | "understood" | "spoken">): string {
  const missing = lacks(l)
  if (l.name === l.native) return missing
  if (!missing) return l.name
  return t(l.understood ? "speech.languages.nameOnlyHears" : "speech.languages.nameOnlySpeaks", { language: l.name })
}

export function underOwn(l: SpeechLanguage): string {
  const voice = l.own?.voiceName
  if (l.name === l.native) return voice ? t("speech.languages.voice", { name: voice }) : t("speech.speak.none")
  return voice
    ? t("speech.languages.nameVoice", { language: l.name, name: voice })
    : t("speech.languages.nameNoVoice", { language: l.name })
}

export const isMoving = (job: SpeechJob | undefined): boolean => job?.status === "waiting" || job?.status === "running"

export const jobFor = (jobs: readonly SpeechJob[], code: string): SpeechJob | undefined =>
  jobs.find((j) => isMoving(j) && j.languages.includes(code))

export const percentOf = (job: Pick<SpeechJob, "bytes" | "total">): number =>
  job.total > 0 ? Math.min(100, Math.max(0, Math.floor((job.bytes / job.total) * 100))) : 0

export function jobText(job: SpeechJob): string {
  if (job.status === "waiting") return t("speech.job.waiting")
  if (job.nextTry) return t("speech.job.again")
  if (job.step === "trial" || job.step === "switch") return t("speech.job.trial")
  return t("speech.job.percent", { percent: percentOf(job) })
}

export const failureOf = (job: SpeechJob): string => t(`speech.job.failed.${job.code ?? "failed"}`)

export function voiceFacts(v: SpeechVoice): string {
  const size = v.here ? bytes(v.disk) : v.bytes > 0 ? bytes(v.bytes) : t("speech.voice.shared")
  const region = regionOf(v.region)
  return region ? t("speech.voice.facts", { region, size }) : size
}

export const proposedVoice = (d: SpeechLanguageDetail): SpeechVoice | undefined =>
  d.voices.find((v) => v.proposed) ?? d.voices[0]

export const choiceOf = (p: SpeechPlanned): SpeechChoice => ({
  language: p.code,
  understand: p.understand,
  voice: p.voice?.id ?? "",
})

export const languagePath = (code: string): string => `/settings/components/language?code=${encodeURIComponent(code)}`

const SAID: Readonly<Record<string, MessageKey>> = {
  "not-built": "speech.error.notBuilt",
  terms: "speech.error.terms",
  space: "speech.job.failed.space",
  missing: "speech.error.missing",
  used: "speech.error.used",
  busy: "speech.error.busy",
  newest: "speech.error.newest",
  source: "speech.error.source",
  engine: "speech.error.engine",
}

/** Runs what speech was asked for and says a refusal in the words of the panel. */
export async function told<T>(run: () => Promise<T>): Promise<T> {
  try {
    return await run()
  } catch (e) {
    const key = SAID[codeOf(e) ?? ""]
    throw key ? new Error(t(key), { cause: e }) : e
  }
}
