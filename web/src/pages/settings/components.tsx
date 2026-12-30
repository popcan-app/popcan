import { Callout, Progress, RadioGroup, RadioGroupItem, StatusDot } from "@popcan/ui"
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import {
  speechComponents,
  speechComponentsLook,
  speechComponentsRemove,
  speechComponentsUpdate,
  speechLanguages,
  type SpeechComponents,
  type SpeechCredit,
  type SpeechJob,
  type SpeechLanguage,
} from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { attempt } from "../../lib/act"
import { announce } from "../../lib/announcer"
import { bytes } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import type { Settings } from "../../lib/settings"
import type { BodyProps } from "./body"
import { useHead } from "./head"
import { failureOf, isMoving, languagePath, namesOf, percentOf, told } from "./languages-model"
import { failInPanel, JobProgress, Native, PlayButton, useSamples, useSpeech } from "./languages-parts"
import { settingsPath } from "./map"
import { Act, Ask, Group, Row } from "./quiet"

const LANGUAGES = settingsPath("components/languages")

const PROJECTS: readonly (readonly [name: string, by: string, text: MessageKey, licence: string, link: string])[] = [
  ["tinyasr", "dkaraush, Telegram Messenger", "speech.thanks.asr", "Apache-2.0", "https://github.com/dkaraush/tinyasr"],
  [
    "Piper",
    "Michael Hansen, Open Home Foundation",
    "speech.thanks.piper",
    "GPL-3.0-or-later",
    "https://github.com/OHF-Voice/piper1-gpl",
  ],
  [
    "eSpeak NG",
    "Jonathan Duddington, Reece H. Dunn",
    "speech.thanks.espeak",
    "GPL-3.0-or-later",
    "https://github.com/espeak-ng/espeak-ng",
  ],
  ["Silero VAD", "Silero Team", "speech.thanks.vad", "MIT", "https://github.com/snakers4/silero-vad"],
  ["ONNX Runtime", "Microsoft", "speech.thanks.runtime", "MIT", "https://github.com/microsoft/onnxruntime"],
]
const EVERYONE = "https://github.com/popcan-app/voice/blob/main/AUTHORS.md"

type Look = readonly [tone: "ok" | "busy" | "warn", text: string]

function versionOf(c: SpeechComponents): Look | undefined {
  const { version, newest, update } = c
  if (!version) return undefined
  if (isMoving(update)) return ["busy", t("speech.version.updating", { version: update?.to ?? newest ?? "" })]
  if (update?.status === "failed" || update?.status === "back") return ["warn", t("speech.version.failed", { version })]
  if (c.newer && newest) return ["ok", t("speech.version.newer", { version, newest })]
  return ["ok", t(newest ? "speech.version.newest" : "speech.version.plain", { version })]
}

function Component({
  title,
  text,
  look,
  end,
  children,
}: {
  title: string
  text: string
  look: Look | undefined
  end?: ReactNode
  children?: ReactNode
}) {
  return (
    <Group
      title={title}
      description={
        <>
          {text}
          {look && (
            <span className="mt-1.5 flex items-center gap-2">
              <StatusDot status={look[0]} label={null} />
              {look[1]}
            </span>
          )}
        </>
      }
      action={end}
    >
      {children}
    </Group>
  )
}

function UpdateState({ c, job }: { c: SpeechComponents; job: SpeechJob }) {
  const version = c.version ?? job.from ?? ""
  const to = job.to ?? c.newest ?? ""
  if (isMoving(job)) {
    const step = t(job.status === "waiting" ? "speech.job.waiting" : `speech.update.step.${job.step ?? "program"}`)
    return (
      <div className="grid gap-2 text-sm text-muted-foreground">
        <span>{job.nextTry ? t("speech.job.again") : step}</span>
        <Progress value={percentOf(job)} label={t("speech.update.label")} valueText={step} />
        <p>{t("speech.update.goOn", { version })}</p>
      </div>
    )
  }
  if (job.status === "back")
    return (
      <Callout tone="warn" title={t("speech.update.backTitle", { version: to })}>
        {t("speech.update.backText", { version })}
      </Callout>
    )
  if (job.status === "failed")
    return (
      <Callout tone="warn" title={t("speech.update.failedTitle", { version: to })}>
        {failureOf(job)} {t("speech.update.failedText", { version })}
      </Callout>
    )
  return null
}

const natives = (all: readonly SpeechLanguage[]) =>
  all.map((l, i) => (
    <span key={l.code}>
      {i > 0 && ", "}
      <Native of={l} />
    </span>
  ))

function Voices({ spoken }: { spoken: readonly SpeechLanguage[] }) {
  const samples = useSamples(failInPanel)
  if (spoken.length === 0) return <Row label={t("speech.speak.none")} />
  return (
    <ul className="grid min-w-0 divide-y divide-border">
      {spoken.map((l) => {
        const voice = l.own?.voice ?? ""
        return (
          <li key={l.code} className="flex min-h-15 min-w-0 items-center gap-3 py-2">
            <PlayButton
              on={samples.playing === voice}
              play={t("speech.voice.playOf", { language: l.name })}
              stop={t("speech.voice.stopOf", { language: l.name })}
              onClick={() => samples.toggle(voice)}
            />
            <span className="grid min-w-0 flex-1 gap-px">
              <Native of={l} className="truncate text-start text-sm font-medium" />
              <span className="text-xs text-muted-foreground [overflow-wrap:anywhere]">{l.own?.voiceName}</span>
            </span>
            <Act
              aria-label={t("speech.speak.changeOf", { language: l.name })}
              onClick={() => navigate(languagePath(l.code))}
            >
              {t("speech.speak.change")}
            </Act>
          </li>
        )
      })}
    </ul>
  )
}

function Versions({ s, waiting, onChanged }: { s: Settings; waiting: boolean; onChanged: () => void }) {
  const [looking, setLooking] = useState(false)
  const look = () => {
    setLooking(true)
    void attempt(async () => {
      const { newer, newest } = await told(() => speechComponentsLook())
      announce(newer && newest ? t("speech.version.plain", { version: newest }) : t("speech.version.looked"))
    }).then(() => {
      setLooking(false)
      onChanged()
    })
  }
  return (
    <Group
      title={t("speech.versions.title")}
      action={
        <Act loading={looking} disabled={waiting} onClick={look}>
          {t("speech.version.look")}
        </Act>
      }
    >
      <RadioGroup
        variant="row"
        aria-label={t("speech.versions.title")}
        value={s.get("voice.versions") || "newest"}
        disabled={!s.ready}
        onValueChange={(v) => void attempt(() => s.put("voice.versions", v))}
      >
        {(["newest", "fixed"] as const).map((v) => (
          <RadioGroupItem
            key={v}
            value={v}
            label={t(`speech.versions.${v}`)}
            description={<span className="whitespace-normal">{t(`speech.versions.${v}Text`)}</span>}
            className="min-h-14 px-0"
          />
        ))}
      </RadioGroup>
    </Group>
  )
}

const Out = ({ href, children }: { href: string; children: string }) => (
  <a
    href={href}
    target="_blank"
    rel="noreferrer noopener"
    className="rounded-xs text-base font-medium underline decoration-border underline-offset-3 hover:decoration-current focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring max-md:py-1.5"
  >
    {children}
  </a>
)

function ThankLine({
  name,
  link,
  by,
  text,
  licence,
}: {
  name: string
  link: string
  by?: string
  text?: string
  licence: string
}) {
  return (
    <li className="grid min-w-0 justify-items-start gap-0.5 text-sm [overflow-wrap:anywhere]">
      <Out href={link}>{name}</Out>
      {by && <span>{by}</span>}
      <span className="text-pretty text-muted-foreground">
        {text} {t("speech.thanks.licence", { licence })}
      </span>
    </li>
  )
}

function Thanks({ credits }: { credits: readonly SpeechCredit[] }) {
  return (
    <section aria-label={t("speech.thanks.title")} className="grid min-w-0 gap-5">
      <Group title={t("speech.thanks.title")} description={t("speech.thanks.text")} />
      <ul className="grid min-w-0 gap-5">
        {PROJECTS.map(([name, by, text, licence, link]) => (
          <ThankLine key={link} name={name} link={link} by={by} text={t(text)} licence={licence} />
        ))}
        {credits.map((c) => (
          <ThankLine
            key={`${c.author} ${c.link} ${c.licence}`}
            name={c.author}
            link={c.link}
            text={c.voices && `${t("speech.thanks.voices", { count: c.voices.length, names: c.voices.join(", ") })}.`}
            licence={c.licence}
          />
        ))}
      </ul>
      <p className="text-sm">
        <Out href={EVERYONE}>{t("speech.thanks.everyone")}</Out>
      </p>
    </section>
  )
}

function useSayUpdated(c: SpeechComponents) {
  const before = useRef(false)
  const moving = isMoving(c.update)
  const ended = c.update === undefined || c.update.status === "done"
  const version = c.version
  useEffect(() => {
    const was = before.current
    before.current = moving
    if (was && !moving && ended && version) announce(t("speech.update.done", { version }))
  }, [moving, ended, version])
}

interface Data {
  c: SpeechComponents
  languages: SpeechLanguage[]
  jobs: SpeechJob[]
}

function Parts({ d, s, onChanged }: { d: Data; s: Settings; onChanged: () => void }) {
  const { c, languages, jobs } = d
  const [asking, setAsking] = useState(false)
  const [starting, setStarting] = useState(false)
  useSayUpdated(c)
  const none = c.version === undefined
  const away = c.state === "unavailable"
  const part = (id: "hear" | "speak") => c.parts.find((p) => p.id === id)
  const of = (id: "hear" | "speak") => languages.filter((l) => part(id)?.languages.includes(l.code))
  const look = versionOf(c)
  const updating = isMoving(c.update)
  const adding = jobs.find((j) => j.kind === "add")
  const failed = c.update?.status === "failed" || c.update?.status === "back"
  const size = c.program + c.parts.reduce((sum, p) => sum + p.disk, 0)
  const memory = part("hear")?.memory
  const update = () => {
    setStarting(true)
    void attempt(() => told(() => speechComponentsUpdate())).then(() => {
      setStarting(false)
      onChanged()
    })
  }
  const remove = () =>
    void attempt(() => told(() => speechComponentsRemove())).then((ok) => {
      if (ok) announce(t("speech.remove.done"))
      onChanged()
    })
  return (
    <>
      {away && <Callout tone="warn" role="status" title={t("speech.unavailable")} />}
      <Component
        title={t("speech.hear.title")}
        text={t(none ? "speech.hear.none" : "speech.hear.text")}
        look={look}
        end={
          none ? (
            away ? undefined : (
              <Act variant="neutral" onClick={() => navigate(LANGUAGES)}>
                {t("speech.hear.choose")}
              </Act>
            )
          ) : (c.newer || failed) && !updating && !away ? (
            <Act loading={starting} disabled={adding !== undefined} onClick={update}>
              {t(failed ? "common.action.retry" : "speech.update.do")}
            </Act>
          ) : undefined
        }
      >
        {!none && (
          <>
            <Row
              label={t("speech.hear.languages")}
              value={of("hear").length > 0 ? natives(of("hear")) : t("speech.hear.noLanguage")}
            >
              <Act
                aria-label={t("settings.general.changeOf", { name: t("speech.hear.languages") })}
                onClick={() => navigate(LANGUAGES)}
              >
                {t("speech.speak.change")}
              </Act>
            </Row>
            <Row
              label={t("speech.hear.space")}
              hint={memory ? t("speech.hear.spaceHint", { size: bytes(memory) }) : undefined}
              value={bytes(part("hear")?.disk ?? 0)}
            />
          </>
        )}
      </Component>
      {c.update && <UpdateState c={c} job={c.update} />}
      {adding && <JobProgress job={adding} language={namesOf(adding.languages)} />}
      {!none && (
        <Component title={t("speech.speak.title")} text={t("speech.speak.text")} look={look}>
          <Voices spoken={languages.filter((l) => l.own?.voice)} />
          <Row label={t("speech.hear.space")} value={bytes(part("speak")?.disk ?? 0)} />
        </Component>
      )}
      {!none && <Versions s={s} waiting={updating} onChanged={onChanged} />}
      <Thanks credits={c.credits} />
      {!none && (
        <Act
          variant="danger-ghost"
          className="justify-self-start"
          disabled={updating || adding !== undefined}
          onClick={() => setAsking(true)}
        >
          {t("speech.remove.do")}
        </Act>
      )}
      <Ask
        open={asking}
        onClose={() => setAsking(false)}
        title={t("speech.remove.question")}
        description={t("speech.remove.text", { size: bytes(size) })}
        confirm={t("speech.remove.do")}
        cancel={t("speech.remove.keep")}
        tone="danger"
        onConfirm={remove}
      />
    </>
  )
}

/** The parts Popcan gets when the owner wants them: what hears and what speaks, and who made them. */
export function Components({ s }: BodyProps) {
  useHead(useMemo(() => ({ description: t("speech.about") }), []))
  const q = useSpeech<Data>(
    "speech-components",
    async () => {
      const [c, l] = await Promise.all([speechComponents(), speechLanguages()])
      return { c, languages: l.languages, jobs: l.jobs }
    },
    (d) => isMoving(d.c.update) || d.jobs.length > 0,
  )
  return <Loaded q={q}>{(d) => <Parts d={d} s={s} onChanged={q.reload} />}</Loaded>
}
