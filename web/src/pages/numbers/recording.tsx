import {
  Button,
  ConsentCheck,
  Dialog,
  DialogContent,
  Field,
  Progress,
  RadioGroup,
  RadioGroupItem,
  SettingsSelect,
  TextButton,
} from "@popcan/ui"
import { Mic, Play, Square } from "lucide-react"
import { useCallback, useEffect, useRef, useState } from "react"
import { callsNoticePhraseDelete, callsNoticePhraseSet, callsNoticeSet, type CallNotice } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { locale, t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, errorText } from "../../lib/act"
import { announce } from "../../lib/announcer"
import { dateTime } from "../../lib/format"
import { PHRASE_RATE, PHRASE_SECONDS, phraseWav, toBase64 } from "../../lib/phrase-wav"
import { keepChoices, phraseOf, type NoticeScope } from "../calls/calls-model"
import { Failed, Quiet, Row, Rows, Section, soft, wideSelect, type Settings, touch } from "./bits"
import { recordOptions } from "./connect"

const SOUND_PATH = "/api/v1/calls/notice/sound"

export function languageName(code: string): string {
  return new Intl.DisplayNames([locale], { type: "language" }).of(code) ?? code
}

export function recordingSays(when: string | undefined, scope: NoticeScope | undefined): string {
  const says = t(
    when === "every"
      ? "numbers.recording.says.every"
      : when === "waits"
        ? "numbers.recording.says.waits"
        : "numbers.recording.says.manual",
  )
  return scope ? t(`numbers.recording.says.notice.${scope}`, { when: says }) : says
}

/** Plays one sound at a time and stops it with the page. */
function usePlayer() {
  const player = useRef<{ audio: HTMLAudioElement; free?: () => void }>(undefined)
  const [playing, setPlaying] = useState(false)
  const stop = useCallback(() => {
    player.current?.audio.pause()
    player.current?.free?.()
    player.current = undefined
    setPlaying(false)
  }, [])
  useEffect(() => stop, [stop])
  const play = (src: string, free?: () => void) => {
    stop()
    const audio = new Audio(src)
    player.current = { audio, free }
    audio.addEventListener("ended", stop)
    setPlaying(true)
    void attempt(() =>
      audio.play().catch((e: unknown) => {
        if (player.current?.audio !== audio) return
        stop()
        throw e
      }),
    )
  }
  return { playing, play, stop }
}

const served = () => `${SOUND_PATH}?at=${Date.now()}`

function told(n: CallNotice): string {
  const language = languageName(n.language)
  const words = n.phrases.find((p) => p.language === n.language)?.[n.kind] ?? ""
  const off = n.changedAt ? t("numbers.notice.changed", { when: dateTime(n.changedAt) }) : ""
  if (n.scope === "off") return [t("numbers.notice.off", { language }), off].filter(Boolean).join(" ")
  const hears = n.own
    ? t("numbers.notice.hearsOwn")
    : n.language === locale.split("-")[0]
      ? t("numbers.notice.hears", { phrase: words })
      : t("numbers.notice.heardIn", { language, phrase: words })
  return n.scope === "waits" ? [hears, t("numbers.notice.waits"), off].filter(Boolean).join(" ") : hears
}

export function RecordingSection({
  settings,
  notice,
  hideTitle,
  onNotice,
  onTurnOff,
  onPhrase,
}: {
  settings: Settings
  notice: CallNotice | undefined
  hideTitle: boolean
  onNotice: () => void
  onTurnOff: (scope: "waits" | "off") => void
  onPhrase: () => void
}) {
  const { playing, play, stop } = usePlayer()
  const put = (key: string) => (value: string) => void settings.put(key, value).then((ok) => ok && onNotice())
  const start = settings.value("calls.recordStart") ?? "after"
  const choose = (next: string) => {
    if (!notice || next === notice.scope) return
    if (next !== "on") return onTurnOff(next === "off" ? "off" : "waits")
    void attempt(async () => {
      await callsNoticeSet({ scope: "on" })
      onNotice()
    })
  }
  return (
    <Section
      part="recording"
      title={t("numbers.recording.title")}
      lead={t("numbers.recording.lead")}
      hideTitle={hideTitle}
    >
      <Rows>
        <Row label={t("inbox.calls.settings.record.label")} description={t("inbox.calls.settings.record.description")}>
          <SettingsSelect
            label={t("inbox.calls.settings.record.label")}
            value={settings.value("calls.record") ?? "manual"}
            onValueChange={put("calls.record")}
            options={recordOptions()}
          />
        </Row>
        {notice && (
          <Row
            label={t("callsp.notice.label")}
            description={
              <>
                {told(notice)}
                <span className="mt-1 flex gap-4 max-md:mt-0">
                  {notice.scope !== "off" && (
                    <TextButton
                      className="max-md:min-h-11"
                      aria-label={playing ? t("numbers.phrase.stop") : t("numbers.phrase.playReady")}
                      onClick={() => (playing ? stop() : play(served()))}
                    >
                      {playing ? t("numbers.phrase.stop") : t("numbers.phrase.play")}
                    </TextButton>
                  )}
                  <TextButton
                    className="max-md:min-h-11"
                    aria-label={
                      notice.scope === "off" ? t("numbers.phrase.changeLanguage") : t("numbers.phrase.changeLong")
                    }
                    onClick={() => {
                      stop()
                      onPhrase()
                    }}
                  >
                    {notice.scope === "off" ? t("numbers.phrase.changeLanguage") : t("numbers.phrase.change")}
                  </TextButton>
                </span>
              </>
            }
          >
            <SettingsSelect
              label={t("callsp.notice.label")}
              value={notice.scope}
              onValueChange={choose}
              options={(["on", "waits", "off"] as const).map((v) => ({
                value: v,
                label: t(`numbers.notice.choice.${v}`),
              }))}
            />
          </Row>
        )}
        {notice && notice.scope !== "off" && (
          <Row
            label={t("callsp.start.label")}
            description={start === "once" ? t("callsp.start.onceHint") : t("numbers.recording.start.afterAbout")}
          >
            <SettingsSelect
              label={t("callsp.start.label")}
              value={start}
              onValueChange={put("calls.recordStart")}
              options={[
                { value: "after", label: t("callsp.start.after") },
                { value: "once", label: t("numbers.recording.start.once") },
              ]}
            />
          </Row>
        )}
        <Row label={t("callsp.keep.label")} description={t("numbers.recording.keep.about")}>
          <SettingsSelect
            label={t("callsp.keep.label")}
            value={settings.value("calls.keepDays") ?? "30"}
            onValueChange={put("calls.keepDays")}
            options={keepChoices.map((n) => ({ value: String(n), label: t("callsp.keep.days", { count: n }) }))}
          />
        </Row>
      </Rows>
    </Section>
  )
}

export function NoticeDialog({
  scope: first,
  notice,
  onClose,
  onChanged,
}: {
  scope: "waits" | "off"
  notice: CallNotice
  onClose: () => void
  onChanged: () => void
}) {
  const [scope, setScope] = useState(first)
  const [read, setRead] = useState(false)
  const [busy, setBusy] = useState(false)
  const turnOff = () => {
    setBusy(true)
    void attempt(async () => {
      await callsNoticeSet({ scope, version: notice.version, accepted: read })
      onChanged()
      onClose()
    }).finally(() => setBusy(false))
  }
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        className={touch}
        size="lg"
        title={t("callsp.notice.dialog.title")}
        footer={
          <>
            <Button variant="neutral" onClick={onClose}>
              {t("callsp.notice.dialog.keep")}
            </Button>
            <Button variant="danger-ghost" disabled={!read} loading={busy} onClick={turnOff}>
              {t("callsp.notice.dialog.off")}
            </Button>
          </>
        }
      >
        <div className="grid max-w-[68ch] gap-3.5 pt-2 pb-2 leading-relaxed">
          <RadioGroup
            aria-label={t("callsp.notice.dialog.scope")}
            className="mb-1.5 gap-3 max-md:gap-5"
            value={scope}
            onValueChange={(next) => {
              setScope(next === "off" ? "off" : "waits")
              setRead(false)
            }}
          >
            <RadioGroupItem value="waits" label={t("callsp.notice.dialog.waits")} />
            <RadioGroupItem value="off" label={t("callsp.notice.dialog.every")} />
          </RadioGroup>
          <p>{t("callsp.notice.dialog.effect")}</p>
          <p>{t("callsp.notice.dialog.law")}</p>
          <div className="grid gap-1.5">
            <p>{t("callsp.notice.dialog.allowed.title")}</p>
            <ul className="grid list-disc gap-1 ps-5 marker:text-muted-foreground">
              <li>{t("callsp.notice.dialog.allowed.automations")}</li>
              <li>{t("callsp.notice.dialog.allowed.placed")}</li>
              <li>{t("callsp.notice.dialog.allowed.law")}</li>
            </ul>
          </div>
          <p>{t("callsp.notice.dialog.kind")}</p>
          <p>{t("callsp.notice.dialog.limits")}</p>
          <ConsentCheck
            className="mt-1 border-t border-border pt-4 leading-normal"
            checked={read}
            onCheckedChange={setRead}
          >
            {t("callsp.notice.dialog.accept")}
          </ConsentCheck>
        </div>
      </DialogContent>
    </Dialog>
  )
}

interface Take {
  wav: Uint8Array<ArrayBuffer>
}

function useTake() {
  const [seconds, setSeconds] = useState<number>()
  const [take, setTake] = useState<Take>()
  const [wrong, setWrong] = useState<string>()
  const finish = useRef<() => void>(undefined)
  const leave = useRef<() => void>(undefined)
  const gone = useRef(false)
  useEffect(() => {
    gone.current = false
    return () => {
      gone.current = true
      leave.current?.()
    }
  }, [])
  const record = async () => {
    const blocks: Float32Array[] = []
    let rate = PHRASE_RATE
    let taken = 0
    setWrong(undefined)
    setTake(undefined)
    const { startCapture } = await import("../../lib/voice-capture")
    if (gone.current) return
    setSeconds(0)
    const end = startCapture({
      noiseSuppression: true,
      onSamples: (samples, at) => {
        rate = at
        blocks.push(samples)
        taken += samples.length
        setSeconds(Math.min(taken / at, PHRASE_SECONDS))
        if (taken >= at * PHRASE_SECONDS) finish.current?.()
      },
      onEnd: (why) => {
        leave.current = undefined
        finish.current = undefined
        if (gone.current) return
        setSeconds(undefined)
        if (why !== "stopped") setWrong(t(why === "insecure" ? "numbers.phrase.insecure" : "numbers.phrase.denied"))
      },
    })
    leave.current = end
    finish.current = () => {
      end()
      if (taken < rate) setWrong(t("numbers.phrase.short"))
      else setTake({ wav: new Uint8Array(phraseWav(blocks, rate)) })
    }
  }
  return { seconds, take, wrong, record: () => void attempt(record), finish: () => finish.current?.(), setWrong }
}

/** The language and the words the other side hears, or the language of voicemail alone while nobody is told. */
export function PhraseDialog({
  notice,
  settings,
  onClose,
  onChanged,
}: {
  notice: CallNotice
  settings: Settings
  onClose: () => void
  onChanged: () => void
}) {
  const silent = notice.scope === "off"
  const model = notice.kind === "transcribed"
  const [language, setLanguage] = useState(notice.language)
  const [own, setOwn] = useState(notice.own)
  const [busy, setBusy] = useState(false)
  const { playing, play, stop } = usePlayer()
  const { seconds, take, wrong, record, finish, setWrong } = useTake()
  const recording = seconds !== undefined
  const kept = notice.own && !take
  const save = async () => {
    setBusy(true)
    try {
      if (!silent && own && take) await callsNoticePhraseSet({ sound: toBase64(take.wav) })
      if (!silent && !own && notice.own) await callsNoticePhraseDelete()
      if (language !== notice.language && !(await settings.put("calls.noticeLanguage", language))) return
      if (own && take) announce(t("callsp.notice.own.saved"))
      onChanged()
      onClose()
    } catch (e) {
      setWrong(e instanceof ApiError && e.status === 422 ? t("numbers.phrase.short") : errorText(e))
    } finally {
      setBusy(false)
    }
  }
  const playTake = () => {
    if (!take) return play(served())
    const src = URL.createObjectURL(new Blob([take.wav], { type: "audio/wav" }))
    play(src, () => URL.revokeObjectURL(src))
  }
  const player = (label: string, start: () => void) => (
    <Button
      {...soft}
      aria-label={playing ? t("numbers.phrase.stop") : label}
      onClick={() => (playing ? stop() : start())}
    >
      {playing ? <Square aria-hidden /> : <Play aria-hidden />}
      {playing ? t("numbers.phrase.stop") : t("numbers.phrase.play")}
    </Button>
  )
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        className={touch}
        title={silent ? t("numbers.phrase.languageTitle") : t("numbers.phrase.title")}
        footer={
          <>
            <Button onClick={onClose}>{t("common.action.cancel")}</Button>
            <Button
              variant="neutral"
              loading={busy}
              disabled={!silent && own && (recording || (!take && !kept))}
              onClick={() => void save()}
            >
              {t("common.action.save")}
            </Button>
          </>
        }
      >
        <div className="grid gap-5 pt-2">
          <Field
            label={t("numbers.phrase.language")}
            description={silent ? t("numbers.phrase.languageOnly") : t("numbers.phrase.languageAbout")}
          >
            <SettingsSelect
              label={t("numbers.phrase.language")}
              className={wideSelect}
              value={language}
              onValueChange={setLanguage}
              options={notice.phrases.map((p) => ({ value: p.language, label: languageName(p.language) }))}
            />
          </Field>
          {!silent && (
            <>
              <RadioGroup
                aria-label={t("numbers.phrase.kind")}
                className="gap-4 max-md:gap-5"
                value={own ? "own" : "ready"}
                disabled={recording}
                onValueChange={(next) => {
                  stop()
                  setOwn(next === "own")
                }}
              >
                <RadioGroupItem
                  value="ready"
                  label={t("numbers.phrase.ready")}
                  description={
                    <span dir="auto">{`“${phraseOf(notice.phrases, language, model ? "any" : undefined)}”`}</span>
                  }
                />
                <RadioGroupItem
                  value="own"
                  label={t("numbers.phrase.own")}
                  description={model ? t("numbers.phrase.aboutModel") : t("numbers.phrase.about")}
                />
              </RadioGroup>
              {(own || (!notice.own && language === notice.language)) && (
                <div className="grid min-h-20 content-center gap-3 border-t border-border pt-4">
                  {!own && (
                    <div className="justify-self-start">
                      {player(t("numbers.phrase.playReady"), () => play(served()))}
                    </div>
                  )}
                  {own && recording && (
                    <div className="flex items-center gap-4">
                      <Button {...soft} onClick={finish}>
                        <Square aria-hidden />
                        {t("numbers.phrase.stop")}
                      </Button>
                      <Progress
                        className="flex-1"
                        label={t("numbers.phrase.progress")}
                        value={seconds}
                        max={PHRASE_SECONDS}
                        valueText={t("numbers.phrase.seconds", {
                          seconds: Math.floor(seconds),
                          total: PHRASE_SECONDS,
                        })}
                      />
                      <span aria-hidden className="w-12 text-end text-muted-foreground tabular-nums">
                        {t("numbers.phrase.seconds", { seconds: Math.floor(seconds), total: PHRASE_SECONDS })}
                      </span>
                    </div>
                  )}
                  {own && !recording && (
                    <div className="grid gap-3">
                      {take && <Quiet>{t("numbers.phrase.recorded")}</Quiet>}
                      <div className="flex flex-wrap gap-2">
                        {(take || kept) && player(t("numbers.phrase.playOwn"), playTake)}
                        <Button
                          {...soft}
                          onClick={() => {
                            stop()
                            record()
                          }}
                        >
                          <Mic aria-hidden />
                          {take || kept ? t("numbers.phrase.again") : t("numbers.phrase.record")}
                        </Button>
                      </div>
                    </div>
                  )}
                </div>
              )}
              <Failed text={wrong} />
            </>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}
