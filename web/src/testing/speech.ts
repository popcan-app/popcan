import type {
  SpeechAdd,
  SpeechChange,
  SpeechChoice,
  SpeechComponents,
  SpeechJob,
  SpeechLanguage,
  SpeechLanguageDetail,
  SpeechPlan,
  SpeechVoice,
  SpeechWish,
} from "../api/api.gen"
import { Refusal, type Asked, type Route } from "./server"

const MB = 2 ** 20

interface Known {
  code: string
  name: string
  native: string
  /** The download that makes Popcan understand it. */
  hear?: string
  voices: SpeechVoice[]
}

const voice = (id: string, name: string, more: Partial<SpeechVoice> = {}): SpeechVoice => ({
  id,
  name,
  bytes: 63 * MB,
  disk: 70 * MB,
  here: false,
  used: false,
  proposed: false,
  author: "A maker",
  licence: "CC-BY-4.0",
  link: "https://example.org/maker",
  ...more,
})

const known = (): Known[] => [
  { code: "ar", name: "Arabic", native: "العربية", hear: "ar", voices: [voice("ar-1", "Kareem")] },
  { code: "hr", name: "Croatian", native: "Hrvatski", hear: "balkan", voices: [] },
  {
    code: "en",
    name: "English",
    native: "English",
    hear: "en-ru-uk",
    voices: [
      voice("en-1", "Amy", { region: "US", proposed: true }),
      voice("en-2", "Alan", { region: "GB" }),
      voice("en-3", "Nova", { terms: "fair-use", licence: "Fair use" }),
    ],
  },
  { code: "de", name: "German", native: "Deutsch", hear: "de", voices: [voice("de-1", "Kerstin")] },
  { code: "lt", name: "Lithuanian", native: "Lietuvių", hear: "lt", voices: [voice("lt-1", "Ingute")] },
  { code: "no", name: "Norwegian", native: "Norsk", hear: "no", voices: [voice("no-1", "Kari")] },
  { code: "ru", name: "Russian", native: "Русский", hear: "en-ru-uk", voices: [voice("ru-1", "Irina")] },
  {
    code: "uk",
    name: "Ukrainian",
    native: "Українська",
    hear: "en-ru-uk",
    voices: [voice("uk-2", "Vira", { terms: "fair-use" }), voice("uk-1", "Lada")],
  },
  { code: "cy", name: "Welsh", native: "Cymraeg", voices: [voice("cy-1", "Bryn")] },
]

const HEAR = 33 * MB
const last = (path: string) => decodeURIComponent(path.slice(path.lastIndexOf("/") + 1))

/** Popcan's own speech in memory, with the rules of the server. A download ends when a test calls `finish`. */
export function speechServer({
  own = {},
  version = "1.4.0",
  free = 10_000 * MB,
}: { own?: Record<string, string>; version?: string; free?: number } = {}) {
  const all = known()
  const mine = new Map<string, { understood: boolean; voice?: string }>()
  const accepted = new Set<string>()
  const jobs: { job: SpeechJob; choices: SpeechChoice[] }[] = []
  const state: Partial<SpeechComponents> = Object.keys(own).length > 0 ? { version, newest: version } : {}
  const played: string[] = []
  let ids = 0

  const of = (code: string) => {
    const found = all.find((l) => l.code === code)
    if (!found) throw new Error(`no language ${code}`)
    return found
  }
  const take = (c: SpeechChoice) => {
    const l = of(c.language)
    const before = mine.get(l.code)
    const id = c.voice ?? before?.voice ?? (l.voices.find((v) => v.proposed) ?? l.voices[0])?.id
    for (const v of l.voices) if (v.id === id) Object.assign(v, { here: true, bytes: 0 })
    mine.set(l.code, { understood: c.understand ?? l.hear !== undefined, voice: id || undefined })
    state.version ??= version
    state.newest ??= version
  }
  for (const [code, id] of Object.entries(own)) take({ language: code, voice: id })

  const hearing = (l: Known) => all.some((x) => x.hear === l.hear && mine.get(x.code)?.understood)
  const shown = (l: Known): SpeechLanguage => {
    const has = mine.get(l.code)
    return {
      code: l.code,
      name: l.name,
      native: l.native,
      understood: l.hear !== undefined,
      spoken: l.voices.length > 0,
      own: has && { ...has, voiceName: l.voices.find((v) => v.id === has.voice)?.name },
    }
  }
  const voices = (l: Known) =>
    l.voices.map((v) => ({
      ...v,
      used: mine.get(l.code)?.voice === v.id,
      terms: v.terms && !accepted.has(v.terms) ? v.terms : undefined,
    }))
  const detail = (code: string): SpeechLanguageDetail => {
    const l = of(code)
    const job = jobs.findLast((j) => j.job.languages.includes(code))?.job
    return {
      ...shown(l),
      hearing: l.hear
        ? {
            here: hearing(l),
            bytes: hearing(l) ? 0 : HEAR,
            disk: HEAR,
            with: all.filter((x) => x.hear === l.hear && x !== l).map((x) => x.code),
          }
        : undefined,
      voices: voices(l),
      job: job && ["waiting", "running", "failed"].includes(job.status) ? job : undefined,
    }
  }
  const plan = ({ browser = [], choices }: SpeechWish): SpeechPlan => {
    const wanted =
      choices ??
      [...new Set(browser.map((b) => b.split("-")[0]!))]
        .filter((c) => all.some((l) => l.code === c))
        .map((language) => ({ language }))
    const planned = (wanted as SpeechChoice[]).map((c) => {
      const l = of(c.language)
      const id = c.voice ?? mine.get(l.code)?.voice ?? (l.voices.find((v) => v.proposed) ?? l.voices[0])?.id
      return {
        code: l.code,
        name: l.name,
        native: l.native,
        understand: c.understand ?? l.hear !== undefined,
        voice: voices(l).find((v) => v.id === id),
      }
    })
    const groups = new Set(planned.filter((p) => p.understand && !hearing(of(p.code))).map((p) => of(p.code).hear))
    const heard = groups.size * HEAR
    const spoken = planned.reduce((sum, p) => sum + (p.voice?.bytes ?? 0), 0)
    const terms = [...new Set(planned.flatMap((p) => p.voice?.terms ?? []))]
    return {
      choices: planned,
      hearing: heard,
      voices: spoken,
      program: 0,
      bytes: heard + spoken,
      disk: heard + spoken,
      free,
      fits: heard + spoken <= free,
      terms: terms.map((id) => ({ id, title: "Fair use terms", link: "https://example.org/terms" })),
    }
  }
  const moving = () => jobs.map((j) => j.job).filter((j) => j.status === "running" || j.status === "waiting")
  const components = (): SpeechComponents => {
    const codes = [...mine.keys()]
    return {
      state: state.version ? "ready" : "none",
      newer: false,
      program: 20 * MB,
      parts: [
        { id: "hear", languages: codes.filter((c) => mine.get(c)?.understood), disk: HEAR, memory: 120 * MB },
        { id: "speak", languages: codes.filter((c) => mine.get(c)?.voice), disk: 70 * MB, memory: 100 * MB },
      ],
      credits: [
        { author: "A maker", licence: "CC-BY-4.0", link: "https://example.org/maker", voices: ["Amy", "Ingute"] },
      ],
      ...state,
    }
  }
  const start = (over: Partial<SpeechJob>, choices: SpeechChoice[] = []): SpeechJob => {
    const job: SpeechJob = {
      id: `job-${++ids}`,
      kind: "add",
      status: "running",
      step: "models",
      languages: choices.map((c) => c.language),
      bytes: 46,
      total: 100,
      started: 1,
      ...over,
    }
    jobs.push({ job, choices })
    return job
  }

  const routes: Record<string, Route> = {
    "GET /speech/languages": () => ({
      languages: all.map(shown),
      understood: 8,
      spoken: 8,
      disk: mine.size * 100 * MB,
      jobs: moving(),
    }),
    "GET /speech/languages/*": (_, { path }: Asked) => detail(last(path)),
    "POST /speech/plan": (body) => plan(body as SpeechWish),
    "POST /speech/languages": (body) => {
      const { choices, terms = [] } = body as SpeechAdd
      if (plan({ choices }).terms.some((x) => !terms.includes(x.id))) return new Refusal(409, { code: "terms" })
      for (const id of terms) accepted.add(id)
      return start({}, choices)
    },
    "PATCH /speech/languages/*": (body, { path }) => {
      const code = last(path)
      const has = mine.get(code)
      const { understand, voice: id } = body as SpeechChange
      if (!has) return new Refusal(409, { code: "missing" })
      mine.set(code, { understood: understand ?? has.understood, voice: id ?? has.voice })
      return detail(code)
    },
    "DELETE /speech/languages/*": (_, { path }) => void mine.delete(last(path)),
    "DELETE /speech/voices/*": (_, { path }) => {
      for (const v of all.flatMap((l) => l.voices))
        if (v.id === last(path)) Object.assign(v, { here: false, bytes: 63 * MB })
    },
    "GET /speech/terms/*": (_, { path }) => ({
      id: last(path),
      title: "Fair use terms",
      link: "https://example.org/terms",
      text: "Do no harm with this voice.",
    }),
    "GET /speech/components": components,
    "POST /speech/components/look": components,
    "POST /speech/components/update": () => {
      state.update = start({ kind: "update", step: "program", from: state.version, to: state.newest })
      return state.update
    },
    "DELETE /speech/components": () => {
      mine.clear()
      for (const k of ["version", "newest", "newer", "update"] as const) delete state[k]
    },
    "POST /speech/jobs/*/stop": (_, { path }) => {
      const found = jobs.find((j) => path.includes(`/${j.job.id}/`))
      if (!found) return new Refusal(404)
      found.job.status = "stopped"
      return found.job
    },
  }
  return {
    routes,
    state,
    mine,
    jobs,
    played,
    finish: () => {
      for (const j of jobs) {
        if (j.job.status !== "running") continue
        j.job.status = "done"
        for (const c of j.choices) take(c)
      }
    },
  }
}

/** Stands in for the sound of the browser: what was played, what plays now, and whether it can. */
export function fakeAudio(played: string[], works = true) {
  const real = globalThis.Audio
  let sounding = 0
  class Sound extends EventTarget {
    readonly src: string
    private on = false
    constructor(src: string) {
      super()
      this.src = src
    }
    play() {
      played.push(this.src)
      if (!works) return Promise.reject(new DOMException("no", "NotSupportedError"))
      this.on = true
      sounding++
      return Promise.resolve()
    }
    pause() {
      if (this.on) sounding--
      this.on = false
    }
  }
  Object.assign(globalThis, { Audio: Sound })
  return {
    sounding: () => sounding,
    stop: () => void Object.assign(globalThis, { Audio: real }),
  }
}
