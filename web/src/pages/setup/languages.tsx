import { Button, cn } from "@popcan/ui"
import { Plus, X } from "lucide-react"
import { useRef, useState } from "react"
import {
  speechAdd,
  speechLanguage,
  speechLanguages,
  speechPlan,
  type SpeechChoice,
  type SpeechLanguage,
  type SpeechPlan,
  type SpeechPlanned,
  type SpeechTerms,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { ErrorLine } from "../../lib/act"
import { bytes } from "../../lib/format"
import { useQuery } from "../../lib/use-query"
import { choiceOf, findLanguages, nearLanguages, told } from "../settings/languages-model"
import {
  Finder,
  LanguageLine,
  Native,
  NoLanguage,
  noRoom,
  PlayButton,
  TermsDialog,
  useSamples,
} from "../settings/languages-parts"
import { Dlg } from "../settings/quiet"
import { Note, wide } from "./parts"

const NEAR = 8

export interface LanguagesState {
  /** Nothing before the server has made its proposal, or when it cannot. */
  plan: SpeechPlan | undefined
  failed: boolean
  own: boolean
  languages: readonly SpeechLanguage[]
  terms: readonly SpeechTerms[] | undefined
  add: (code: string) => void
  remove: (code: string) => void
  /** Starts the download. False: the terms of a voice have to be read first. */
  send: () => Promise<boolean>
  accept: (ids: string[]) => Promise<void>
  /** Takes other voices in place of those whose terms the owner does not want. */
  refuse: () => Promise<void>
}

/** What the owner chooses in the step of the languages. Nothing is downloaded before `send`. */
export function useLanguages(on: boolean): LanguagesState {
  const [chosen, setChosen] = useState<readonly SpeechChoice[]>()
  const [terms, setTerms] = useState<readonly SpeechTerms[]>()
  const sent = useRef<string>(undefined)
  const [last, setLast] = useState<SpeechPlan>()
  const asked = chosen === undefined ? "" : JSON.stringify(chosen)
  const plans = useQuery(`setup:speech:${on}:${asked}`, () =>
    on
      ? speechPlan(chosen ? { choices: [...chosen] } : { browser: navigator.languages.slice(0, 20) })
      : Promise.resolve(undefined),
  )
  const all = useQuery(`setup:languages:${on}`, () => (on ? speechLanguages() : Promise.resolve(undefined)))
  if (plans.data && plans.data !== last) setLast(plans.data)
  const plan = plans.data ?? last
  const now = (): readonly SpeechChoice[] => chosen ?? plan?.choices.map(choiceOf) ?? []

  const start = async (choices: readonly SpeechChoice[], accepted: string[]) => {
    await told(() => speechAdd({ choices: [...choices], ...(accepted.length > 0 && { terms: accepted }) }))
    sent.current = JSON.stringify(choices)
  }
  return {
    plan,
    failed: plans.error !== undefined && !plan,
    own: chosen !== undefined,
    languages: all.data?.languages ?? [],
    terms,
    add: (code) => !now().some((c) => c.language === code) && setChosen([...now(), { language: code }]),
    remove: (code) => setChosen(now().filter((c) => c.language !== code)),
    async send() {
      const choices = now()
      if (choices.length === 0 || sent.current === JSON.stringify(choices)) return true
      const fresh = await told(() => speechPlan({ choices: [...choices] }))
      if (!fresh.fits) throw noRoom(fresh)
      if (fresh.terms.length > 0) {
        setTerms(fresh.terms)
        return false
      }
      await start(choices, [])
      return true
    },
    async accept(ids) {
      setTerms(undefined)
      await start(now(), ids)
    },
    async refuse() {
      const refused = new Set(terms?.map((x) => x.id))
      setTerms(undefined)
      const { choices } = await told(() => speechPlan({ choices: [...now()] }))
      const next = await Promise.all(
        choices.map(async (p) => {
          if (!p.voice?.terms || !refused.has(p.voice.terms)) return choiceOf(p)
          const { voices } = await told(() => speechLanguage({ code: p.code }))
          const other = voices.find((v) => !v.terms || !refused.has(v.terms))
          return { language: p.code, understand: p.understand, voice: other?.id ?? "" }
        }),
      )
      setChosen(next.filter((c) => c.understand || c.voice))
    },
  }
}

function Chosen({
  planned: p,
  playing,
  onPlay,
  onRemove,
}: {
  planned: SpeechPlanned
  playing: boolean
  onPlay: (voice: string) => void
  onRemove: () => void
}) {
  const { voice } = p
  const facts = voice ? t("speech.languages.voice", { name: voice.name }) : t("speech.speak.none")
  return (
    <li className="flex min-h-18 min-w-0 items-center gap-3.5 py-3">
      {voice ? (
        <PlayButton
          large
          on={playing}
          play={t("speech.voice.playOf", { language: p.name })}
          stop={t("speech.voice.stopOf", { language: p.name })}
          onClick={() => onPlay(voice.id)}
        />
      ) : (
        <span className="size-11 shrink-0" />
      )}
      <span className="grid min-w-0 flex-1 gap-0.5">
        <Native of={p} className="truncate text-start text-title font-medium" />
        <span className="text-base text-muted-foreground [overflow-wrap:anywhere]">
          {p.understand ? facts : `${facts}. ${t("speech.languages.onlySpeaks")}`}
        </span>
      </span>
      <Button
        variant="quiet"
        aria-label={t("setup.languages.remove", { language: p.name })}
        className="size-11 rounded-xl p-0"
        onClick={onRemove}
      >
        <X aria-hidden className="size-4.5!" />
      </Button>
    </li>
  )
}

function AddDialog({ s, onClose }: { s: LanguagesState; onClose: () => void }) {
  const [query, setQuery] = useState("")
  const shown = query.trim() ? findLanguages(s.languages, query) : nearLanguages(s.languages, navigator.languages, NEAR)
  return (
    <Dlg title={t("setup.languages.add")} onClose={onClose}>
      <Finder first count={s.languages.length} query={query} onQuery={setQuery} />
      <div className="min-h-88">
        {shown.length === 0 && query.trim() ? (
          <NoLanguage query={query} />
        ) : (
          <ul aria-label={t("speech.languages.list")} className="-mx-3 grid">
            {shown.map((l) => (
              <LanguageLine
                key={l.code}
                language={l}
                chosen={s.plan?.choices.some((p) => p.code === l.code) === true}
                onChoose={() => {
                  s.add(l.code)
                  onClose()
                }}
              />
            ))}
          </ul>
        )}
      </div>
    </Dlg>
  )
}

function note({ plan, own, languages }: LanguagesState): string {
  if (!plan || plan.choices.length === 0) return t("setup.languages.none")
  const size = bytes(plan.bytes)
  return [
    plan.bytes > 0 && t(own ? "setup.languages.noteOwn" : "setup.languages.note", { size }),
    languages.length > 0 && t("setup.languages.more", { count: languages.length }),
    plan.terms.length > 0 && t("speech.terms.setup", { count: plan.terms.length }),
  ]
    .filter(Boolean)
    .join(" ")
}

export function LanguagesStep({ s }: { s: LanguagesState }) {
  const [adding, setAdding] = useState(false)
  const [silent, setSilent] = useState<string>()
  const samples = useSamples(setSilent)
  const adder = useRef<HTMLButtonElement>(null)
  if (s.failed) return <Note>{t("setup.languages.later")}</Note>
  if (!s.plan)
    return (
      <p role="status" className="text-base text-muted-foreground">
        {t("app.loading")}
      </p>
    )
  const { plan } = s
  return (
    <>
      <div className="grid gap-3">
        {plan.choices.length > 0 && (
          <ul
            aria-label={t("setup.languages.yours")}
            className="grid min-w-0 divide-y divide-border border-y border-border"
          >
            {plan.choices.map((p) => (
              <Chosen
                key={p.code}
                planned={p}
                playing={p.voice !== undefined && samples.playing === p.voice.id}
                onPlay={(voice) => {
                  setSilent(undefined)
                  samples.toggle(voice)
                }}
                onRemove={() => {
                  adder.current?.focus()
                  s.remove(p.code)
                }}
              />
            ))}
          </ul>
        )}
        <ErrorLine text={silent} />
        {s.languages.length > 0 && (
          <Button
            ref={adder}
            variant="ghost"
            className={cn(wide, "-ms-4 justify-self-start px-4 text-base")}
            onClick={() => setAdding(true)}
          >
            <Plus aria-hidden className="size-4.5!" />
            {t("setup.languages.add")}
          </Button>
        )}
      </div>
      <div role="status" className="grid gap-2">
        <Note>{note(s)}</Note>
        {!plan.fits && (
          <p className="text-base text-danger">
            {t("setup.languages.space", { needed: bytes(plan.disk), free: bytes(plan.free) })}
          </p>
        )}
      </div>
      {adding && <AddDialog s={s} onClose={() => setAdding(false)} />}
    </>
  )
}

export function LanguagesTerms({
  s,
  onAccept,
  onRefuse,
}: {
  s: LanguagesState
  onAccept: (ids: string[]) => void
  onRefuse: () => void
}) {
  return s.terms ? <TermsDialog terms={s.terms} onAccept={onAccept} onClose={onRefuse} /> : null
}
