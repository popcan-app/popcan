import { Button, cn, IconButton, Input, Progress } from "@popcan/ui"
import { Check, ChevronRight, Play, Search, Square } from "lucide-react"
import { useCallback, useEffect, useRef, useState, type MouseEvent, type ReactNode } from "react"
import {
  speechAdd,
  speechJobStop,
  speechPlan,
  speechTerms,
  type SpeechChoice,
  type SpeechJob,
  type SpeechLanguage,
  type SpeechPlan,
  type SpeechTerms,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt, ErrorLine, errorText } from "../../lib/act"
import { bytes } from "../../lib/format"
import { pollWhileShown } from "../../lib/page-visible"
import { followLink } from "../../lib/router"
import { useQuery, type Query } from "../../lib/use-query"
import { useServerEvents } from "../../lib/widget-events"
import { jobText, languagePath, percentOf, told, underName } from "./languages-model"
import { Act, Dlg } from "./quiet"

const EVENTS_PATH = "/api/v1/speech/events"
const MOVING_MS = 1_500

/** Reads something of speech again when the server says that it changed, and often while a download runs. */
export function useSpeech<T>(key: string, read: () => Promise<T>, moves: (data: T) => boolean): Query<T> {
  const q = useQuery(key, () => told(read))
  const { data, reload } = q
  useServerEvents(EVENTS_PATH, reload)
  const moving = data !== undefined && moves(data)
  useEffect(() => (moving ? pollWhileShown(reload, MOVING_MS) : undefined), [moving, reload])
  return q
}

export interface Samples {
  playing: string | undefined
  toggle: (voice: string) => void
}

/** Plays one sample at a time and stops it with the page. */
export function useSamples(onFail: (text: string) => void): Samples {
  const audio = useRef<HTMLAudioElement>(undefined)
  const [playing, setPlaying] = useState<string>()
  const stop = useCallback(() => {
    const last = audio.current
    audio.current = undefined
    last?.pause()
    setPlaying(undefined)
  }, [])
  useEffect(() => stop, [stop])
  const toggle = (voice: string) => {
    const same = playing === voice
    stop()
    if (same) return
    const next = new Audio(`/api/v1/speech/voices/${encodeURIComponent(voice)}/sample`)
    audio.current = next
    setPlaying(voice)
    const fail = () => {
      if (audio.current !== next) return
      stop()
      onFail(t("speech.voice.sampleFailed"))
    }
    next.addEventListener("ended", () => audio.current === next && stop())
    next.addEventListener("error", fail)
    next.play().catch(fail)
  }
  return { playing, toggle }
}

export const failInPanel = (text: string) => void attempt(() => Promise.reject(new Error(text)))

export function PlayButton({
  on,
  play,
  stop,
  large,
  onClick,
}: {
  on: boolean
  play: string
  stop: string
  large?: boolean
  onClick: () => void
}) {
  return (
    <IconButton
      label={on ? stop : play}
      onClick={onClick}
      className={cn("shrink-0 rounded-full bg-hover max-md:size-11", large ? "size-11" : "size-9")}
    >
      {on ? (
        <Square aria-hidden className="size-3.5! fill-current" />
      ) : (
        <Play aria-hidden className="ms-0.5 size-4! fill-current" />
      )}
    </IconButton>
  )
}

/** The name of a language in the language itself. */
export const Native = ({ of, className }: { of: Pick<SpeechLanguage, "code" | "native">; className?: string }) => (
  <span lang={of.code} dir="auto" className={className}>
    {of.native}
  </span>
)

export function Finder({
  count,
  query,
  onQuery,
  first,
}: {
  count: number
  query: string
  onQuery: (query: string) => void
  first?: boolean
}) {
  const root = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (first) root.current?.querySelector("input")?.focus()
  }, [first])
  return (
    <div ref={root}>
      <Input
        type="search"
        variant="search"
        aria-label={t("speech.languages.search")}
        placeholder={t("speech.languages.searchCount", { count })}
        start={<Search aria-hidden />}
        value={query}
        onChange={(e) => onQuery(e.target.value)}
        className="min-h-10 max-md:min-h-11 max-md:text-base"
      />
    </div>
  )
}

export function LanguageLine({
  language,
  chosen,
  onChoose,
}: {
  language: SpeechLanguage
  chosen: boolean
  /** Without it the line opens the page of the language. */
  onChoose?: () => void
}) {
  const under = underName(language)
  const props = {
    className:
      "flex min-h-13 w-full min-w-0 items-center gap-3 rounded-lg px-3 py-1.5 text-start outline-hidden hover:bg-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring",
    children: (
      <>
        <span className="grid min-w-0 flex-1 gap-px">
          <Native of={language} className="truncate text-start text-base font-medium" />
          {under && <span className="text-sm text-muted-foreground [overflow-wrap:anywhere]">{under}</span>}
        </span>
        {chosen ? (
          <>
            <Check aria-hidden className="size-4 shrink-0" />
            <span className="sr-only">{t("speech.languages.chosen")}</span>
          </>
        ) : onChoose ? null : (
          <ChevronRight aria-hidden className="size-4 shrink-0 text-muted-foreground md:hidden rtl:-scale-x-100" />
        )}
      </>
    ),
  }
  return (
    <li className="min-w-0">
      {onChoose ? (
        <button type="button" onClick={onChoose} {...props} />
      ) : (
        <a
          href={languagePath(language.code)}
          onClick={(e: MouseEvent<HTMLAnchorElement>) => followLink(e)}
          {...props}
        />
      )}
    </li>
  )
}

export function NoLanguage({ query }: { query: string }) {
  return (
    <div className="grid gap-1.5 py-4 text-base">
      <p className="font-medium [overflow-wrap:anywhere]">{t("speech.languages.nothing", { query: query.trim() })}</p>
      <p className="text-pretty text-muted-foreground">{t("speech.languages.nothingText")}</p>
    </div>
  )
}

export function JobProgress({ job, language, className }: { job: SpeechJob; language: string; className?: string }) {
  return (
    <div className={cn("grid min-w-0 gap-1.5 text-sm text-muted-foreground tabular-nums", className)}>
      <span>{jobText(job)}</span>
      <Progress value={percentOf(job)} label={t("speech.job.label", { language })} valueText={jobText(job)} />
    </div>
  )
}

export function StopJob({ job, language, onStopped }: { job: SpeechJob; language: string; onStopped: () => void }) {
  return (
    <Act
      aria-label={t("speech.job.cancelOf", { language })}
      onClick={() => void attempt(() => told(() => speechJobStop({ id: job.id }))).then(onStopped)}
    >
      {t("speech.job.cancel")}
    </Act>
  )
}

type AnyTerms = Pick<SpeechTerms, "id"> & Partial<SpeechTerms>

function TermsText({ terms, onRead }: { terms: AnyTerms; onRead: () => void }) {
  const q = useQuery(`speech-terms:${terms.id}`, () => told(() => speechTerms({ id: terms.id })))
  const here = q.data !== undefined
  const { title, link } = q.data ?? terms
  useEffect(() => {
    if (here) onRead()
  }, [here, onRead])
  return (
    <>
      {title && <h3 className="text-base font-medium [overflow-wrap:anywhere]">{title}</h3>}
      {q.data ? (
        <div
          role="region"
          aria-label={title}
          tabIndex={0}
          dir="auto"
          className="max-h-[50dvh] overflow-y-auto rounded-xl bg-hover p-4 text-sm whitespace-pre-wrap [overflow-wrap:anywhere] focus-visible:outline-2 focus-visible:outline-ring"
        >
          {q.data.text}
        </div>
      ) : q.error ? (
        <div className="grid justify-items-start gap-3">
          <ErrorLine text={errorText(q.error)} />
          <Act onClick={q.reload}>{t("common.action.retry")}</Act>
        </div>
      ) : (
        <p role="status" className="text-sm text-muted-foreground">
          {t("speech.terms.loading")}
        </p>
      )}
      {link && (
        <a
          href={link}
          target="_blank"
          rel="noreferrer noopener"
          className="justify-self-start rounded-xs text-sm underline underline-offset-3 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring max-md:py-2"
        >
          {t("speech.terms.link")}
        </a>
      )}
    </>
  )
}

/** The terms of use of voices, one text after the other. Without `onAccept` they are only shown. */
export function TermsDialog({
  terms,
  onAccept,
  onClose,
}: {
  terms: readonly AnyTerms[]
  onAccept?: (ids: string[]) => void
  onClose: () => void
}) {
  const [at, setAt] = useState(0)
  const [read, setRead] = useState(-1)
  const now = terms[at]
  const onRead = useCallback(() => setRead(at), [at])
  if (!now) return null
  const accept = () => (at + 1 < terms.length ? setAt(at + 1) : onAccept?.(terms.map((x) => x.id)))
  return (
    <Dlg
      onClose={onClose}
      title={t("speech.terms.title")}
      description={t("speech.terms.text")}
      footer={
        onAccept && (
          <>
            <Button onClick={onClose}>{t("speech.terms.refuse")}</Button>
            <Button variant="neutral" disabled={read !== at} onClick={accept}>
              {t("speech.terms.accept")}
            </Button>
          </>
        )
      }
    >
      <TermsText key={now.id} terms={now} onRead={onRead} />
    </Dlg>
  )
}

export const noRoom = (plan: SpeechPlan) =>
  new Error(t("speech.error.space", { needed: bytes(plan.disk), free: bytes(plan.free) }))

/** Downloads what the owner chose: looks whether it fits, shows terms of use that come with it, then asks the server. */
export function useAdding(after: () => void): {
  busy: boolean
  add: (choices: SpeechChoice[]) => void
  dialog: ReactNode
} {
  const [busy, setBusy] = useState(false)
  const [asked, setAsked] = useState<{ choices: SpeechChoice[]; terms: SpeechTerms[] }>()
  const run = useCallback(
    (job: () => Promise<unknown>) => {
      setBusy(true)
      void attempt(() => told(job)).then(() => {
        setBusy(false)
        after()
      })
    },
    [after],
  )
  const add = useCallback(
    (choices: SpeechChoice[]) =>
      run(async () => {
        const plan = await speechPlan({ choices })
        if (!plan.fits) throw noRoom(plan)
        if (plan.terms.length > 0) setAsked({ choices, terms: plan.terms })
        else await speechAdd({ choices })
      }),
    [run],
  )
  return {
    busy,
    add,
    dialog: asked && (
      <TermsDialog
        terms={asked.terms}
        onClose={() => setAsked(undefined)}
        onAccept={(terms) => {
          setAsked(undefined)
          run(() => speechAdd({ choices: asked.choices, terms }))
        }}
      />
    ),
  }
}
