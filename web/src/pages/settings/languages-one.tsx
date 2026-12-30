import { Button, Callout, cn, IconButton } from "@popcan/ui"
import { Check, ChevronDown, Plus, Trash2 } from "lucide-react"
import { useEffect, useId, useMemo, useRef, useState } from "react"
import {
  speechChange,
  speechLanguage,
  speechLanguageRemove,
  speechPlan,
  speechVoiceRemove,
  type SpeechChange,
  type SpeechChoice,
  type SpeechLanguageDetail,
  type SpeechVoice,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { announce } from "../../lib/announcer"
import { bytes } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import { navigate, useLocation } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { useHead } from "./head"
import { failureOf, isMoving, namesOf, proposedVoice, told, voiceFacts } from "./languages-model"
import {
  failInPanel,
  JobProgress,
  PlayButton,
  StopJob,
  TermsDialog,
  useAdding,
  useSamples,
  useSpeech,
  type Samples,
} from "./languages-parts"
import { settingsPath } from "./map"
import { Act, Ask, Flip, Group, Quiet } from "./quiet"

const LIST = settingsPath("components/languages")

function VoiceRow({
  voice: v,
  own,
  chosen,
  samples,
  waiting,
  onChoose,
  onDownload,
  onRemove,
}: {
  voice: SpeechVoice
  /** Whether the language is here, so that a voice is used at once and not only chosen for the download. */
  own: boolean
  chosen: boolean
  samples: Samples
  waiting: boolean
  onChoose: () => void
  onDownload: () => void
  onRemove: () => void
}) {
  const id = useId()
  const name = useRef<HTMLButtonElement>(null)
  const [open, setOpen] = useState(false)
  const [reading, setReading] = useState(false)
  const keep = (run: () => void) => () => {
    name.current?.focus()
    run()
  }
  return (
    <li className="grid min-w-0 py-2">
      <div className="flex min-h-11 min-w-0 items-center gap-3">
        <PlayButton
          on={samples.playing === v.id}
          play={t("speech.voice.play", { name: v.name })}
          stop={t("speech.voice.stop", { name: v.name })}
          onClick={() => samples.toggle(v.id)}
        />
        <button
          ref={name}
          type="button"
          aria-label={t("speech.voice.more", { name: v.name })}
          aria-expanded={open}
          aria-describedby={`${id}-facts ${id}-state`}
          onClick={() => setOpen(!open)}
          className="grid min-h-11 min-w-0 flex-1 content-center gap-px rounded-md text-start focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
        >
          <span className="flex min-w-0 items-center gap-1.5">
            <span dir="auto" className="truncate text-base font-medium">
              {v.name}
            </span>
            <ChevronDown
              aria-hidden
              className={cn(
                "size-3.5 shrink-0 text-muted-foreground transition-transform motion-reduce:transition-none",
                open && "rotate-180",
              )}
            />
          </span>
          <span id={`${id}-facts`} className="text-sm text-muted-foreground [overflow-wrap:anywhere]">
            {voiceFacts(v)}
          </span>
        </button>
        {chosen && (
          <span id={`${id}-state`} className="flex shrink-0 items-center gap-1.5 text-sm font-medium">
            <Check aria-hidden className="size-4" />
            {t(own ? "speech.voice.used" : "speech.voice.chosen")}
          </span>
        )}
        {!chosen && !own && (
          <Act aria-label={t("speech.voice.chooseName", { name: v.name })} onClick={keep(onChoose)}>
            {t("speech.voice.choose")}
          </Act>
        )}
        {!chosen && own && v.here && (
          <>
            <IconButton
              label={t("speech.voice.remove", { name: v.name })}
              disabled={waiting}
              onClick={keep(onRemove)}
              className="text-muted-foreground max-md:size-11"
            >
              <Trash2 aria-hidden />
            </IconButton>
            <Act aria-label={t("speech.voice.useName", { name: v.name })} onClick={keep(onChoose)}>
              {t("speech.voice.use")}
            </Act>
          </>
        )}
        {!chosen && own && !v.here && (
          <Act
            aria-label={t("speech.voice.downloadName", { name: v.name })}
            disabled={waiting}
            onClick={keep(onDownload)}
          >
            {t("speech.voice.download")}
          </Act>
        )}
      </div>
      {open && (
        <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1 ps-12 pt-1 text-sm text-muted-foreground max-md:ps-14">
          <span className="min-w-0 [overflow-wrap:anywhere]">
            {t("speech.voice.by", { author: v.author, licence: v.licence })}
          </span>
          <a
            href={v.link}
            target="_blank"
            rel="noreferrer noopener"
            className="rounded-xs text-foreground underline underline-offset-3 max-md:py-2.5 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          >
            {t("speech.voice.page")}
          </a>
          {v.terms && (
            <Act variant="quiet" className="px-0 text-foreground underline" onClick={() => setReading(true)}>
              {t("speech.terms.read")}
            </Act>
          )}
        </div>
      )}
      {reading && v.terms && <TermsDialog terms={[{ id: v.terms }]} onClose={() => setReading(false)} />}
    </li>
  )
}

function useSayEnd(d: SpeechLanguageDetail) {
  const before = useRef(false)
  const moving = isMoving(d.job)
  const failed = d.job?.status === "failed"
  const here = d.own !== undefined
  useEffect(() => {
    const was = before.current
    before.current = moving
    if (was && !moving && !failed && here) announce(t("speech.language.added", { language: d.name }))
  }, [moving, failed, here, d.name])
}

function One({ d, onChanged }: { d: SpeechLanguageDetail; onChanged: () => void }) {
  const { code, name, own, hearing } = d
  const samples = useSamples(failInPanel)
  const { busy, add, dialog } = useAdding(onChanged)
  const [picked, setPicked] = useState<string>()
  const [hears, setHears] = useState(true)
  const [asking, setAsking] = useState(false)
  useSayEnd(d)
  const job = isMoving(d.job) ? d.job : undefined
  const voice = own ? own.voice : (picked ?? proposedVoice(d)?.id)
  const understands = hearing !== undefined && (own ? own.understood : hears)
  const wanted = useMemo<SpeechChoice[]>(
    () => [{ language: code, understand: understands, voice: voice ?? "" }],
    [code, understands, voice],
  )
  const possible = understands || voice !== undefined
  const plan = useQuery(`speech-plan:${own || !possible ? "" : JSON.stringify(wanted)}`, () =>
    own || !possible ? Promise.resolve(undefined) : speechPlan({ choices: wanted }),
  ).data

  const aside = useMemo(() => {
    if (job)
      return (
        <div className="flex min-w-0 items-center gap-3 max-md:w-full">
          <JobProgress job={job} language={name} className="w-48 max-md:w-auto max-md:flex-1" />
          <StopJob job={job} language={name} onStopped={onChanged} />
        </div>
      )
    if (own) return undefined
    return (
      <Button
        variant="neutral"
        size="lg"
        className="px-5 max-md:min-h-11 max-md:w-full"
        loading={busy}
        disabled={!possible}
        onClick={() => add(wanted)}
      >
        <Plus aria-hidden />
        {plan?.bytes ? t("speech.language.add", { size: bytes(plan.bytes) }) : t("speech.language.addHere")}
      </Button>
    )
  }, [job, own, name, onChanged, busy, possible, plan, add, wanted])
  useHead(
    useMemo(
      () => ({
        title: d.native,
        titleLang: code,
        description: name === d.native ? undefined : name,
        aside,
        parent: { label: t("settings.map.languages.label"), onBack: () => navigate(LIST) },
      }),
      [d.native, code, name, aside],
    ),
  )

  const change = (body: SpeechChange) => void attempt(() => told(() => speechChange({ code }, body))).then(onChanged)
  const understand = (on: boolean) => {
    if (!own) return setHears(on)
    if (!on) return own.voice ? change({ understand: false }) : setAsking(true)
    return hearing?.here
      ? change({ understand: true })
      : add([{ language: code, understand: true, voice: own.voice ?? "" }])
  }
  const remove = () =>
    void attempt(() => told(() => speechLanguageRemove({ code }))).then((ok) => {
      if (!ok) return
      announce(t("speech.language.removed", { language: name }))
      navigate(LIST)
    })

  return (
    <>
      {job && <Quiet>{t("speech.job.leave")}</Quiet>}
      {d.job?.status === "failed" && <Callout tone="danger" role="alert" title={failureOf(d.job)} />}
      {hearing ? (
        <Group>
          <Flip
            label={t("speech.language.understand")}
            hint={
              <>
                {hearing.with.length > 0
                  ? t("speech.language.together", { languages: namesOf(hearing.with) })
                  : t("speech.language.understandHint")}
                <span className="block tabular-nums">{bytes(hearing.here ? hearing.disk : hearing.bytes)}</span>
              </>
            }
            checked={understands}
            disabled={job !== undefined || busy}
            onChange={understand}
          />
        </Group>
      ) : (
        <p className="text-base text-pretty text-muted-foreground">{t("speech.language.cannotHear")}</p>
      )}
      {d.voices.length > 0 ? (
        <Group
          title={t("speech.language.voice")}
          description={t(d.voices.length > 1 ? "speech.language.voiceHint" : "speech.language.oneVoice")}
        >
          <ul aria-label={t("speech.voice.list", { language: name })} className="grid min-w-0 divide-y divide-border">
            {d.voices.map((v) => (
              <VoiceRow
                key={v.id}
                voice={v}
                own={own !== undefined}
                chosen={v.id === voice}
                samples={samples}
                waiting={job !== undefined || busy}
                onChoose={() => (own ? change({ voice: v.id }) : setPicked(v.id))}
                onDownload={() => add([{ language: code, understand: understands, voice: v.id }])}
                onRemove={() => void attempt(() => told(() => speechVoiceRemove({ voice: v.id }))).then(onChanged)}
              />
            ))}
          </ul>
        </Group>
      ) : (
        <Group title={t("speech.language.voice")} description={t("speech.language.noVoice")} />
      )}
      {own && (
        <Act
          variant="danger-ghost"
          className="justify-self-start"
          disabled={job !== undefined}
          onClick={() => setAsking(true)}
        >
          {t("speech.language.remove", { language: name })}
        </Act>
      )}
      <Ask
        open={asking}
        onClose={() => setAsking(false)}
        title={t("speech.language.removeQuestion", { language: name })}
        description={t("speech.language.removeText")}
        confirm={t("speech.language.remove", { language: name })}
        cancel={t("speech.language.removeKeep")}
        tone="danger"
        onConfirm={remove}
      />
      {dialog}
    </>
  )
}

/** One language: whether Popcan understands it, and the voice that speaks it. */
export function OneLanguage() {
  const code = new URLSearchParams(useLocation().split("?")[1] ?? "").get("code") ?? ""
  const q = useSpeech(
    `speech-language:${code}`,
    () => speechLanguage({ code }),
    (d) => isMoving(d.job),
  )
  return <Loaded q={q}>{(d) => <One key={d.code} d={d} onChanged={q.reload} />}</Loaded>
}
