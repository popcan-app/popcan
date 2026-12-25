import {
  Button,
  Checkbox,
  Dialog,
  DialogContent,
  RadioGroup,
  RadioGroupItem,
  SettingsRow,
  SettingsSelect,
} from "@popcan/ui"
import { useEffect, useId, useRef, useState } from "react"
import {
  callsNotice,
  callsNoticePhraseDelete,
  callsNoticePhraseSet,
  callsNoticeSet,
  type CallNotice,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { locale, t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { announce } from "../../lib/announcer"
import { attempt, ErrorLine, errorText } from "../../lib/act"
import { PHRASE_RATE, PHRASE_SECONDS, phraseWav, toBase64 } from "../../lib/phrase-wav"
import { useQuery } from "../../lib/use-query"
import { keepChoices, phraseOf, type NoticeScope } from "../calls/calls-model"

const SOUND_PATH = "/api/v1/calls/notice/sound"

interface Props {
  value: (key: string) => string | undefined
  put: (key: string, value: string) => void
}

function languageName(code: string): string {
  return new Intl.DisplayNames([locale], { type: "language" }).of(code) ?? code
}

export function RecordingSettings({ value, put }: Props) {
  const q = useQuery("calls:notice", () => callsNotice())
  const [asking, setAsking] = useState(false)
  const notice = q.data
  const start = value("calls.recordStart") ?? "after"
  const language = value("calls.noticeLanguage") ?? "en"
  const turnOn = () =>
    void attempt(async () => {
      await callsNoticeSet({ scope: "on" })
      q.reload()
    })
  return (
    <>
      <SettingsRow
        label={t("inbox.calls.settings.record.label")}
        description={t("inbox.calls.settings.record.description")}
      >
        <SettingsSelect
          label={t("inbox.calls.settings.record.label")}
          value={value("calls.record") ?? "manual"}
          options={[
            { value: "manual", label: t("callsp.record.manual") },
            { value: "waits", label: t("callsp.record.waits") },
            { value: "every", label: t("callsp.record.every") },
          ]}
          onValueChange={(v) => put("calls.record", v)}
        />
      </SettingsRow>
      {notice && (
        <SettingsRow
          label={t("callsp.notice.label")}
          description={noticeText(notice, language, value("calls.transcribe"))}
        >
          {notice.scope !== "on" && (
            <Button size="sm" onClick={turnOn}>
              {t("callsp.notice.turnOn")}
            </Button>
          )}
          <Button size="sm" onClick={() => setAsking(true)}>
            {notice.scope === "on" ? t("callsp.notice.dialog.off") : t("callsp.notice.change")}
          </Button>
        </SettingsRow>
      )}
      <SettingsRow label={t("callsp.notice.language.label")} description={t("callsp.notice.language.hint")}>
        <SettingsSelect
          label={t("callsp.notice.language.label")}
          value={language}
          options={(notice?.phrases ?? []).map((p) => ({ value: p.language, label: languageName(p.language) }))}
          onValueChange={(v) => put("calls.noticeLanguage", v)}
        />
      </SettingsRow>
      {notice && notice.scope !== "off" && (
        <>
          <OwnPhrase own={notice.own} onChanged={q.reload} />
          <SettingsRow
            label={t("callsp.start.label")}
            description={start === "once" ? t("callsp.start.onceHint") : t("callsp.start.afterHint")}
          >
            <SettingsSelect
              label={t("callsp.start.label")}
              value={start}
              options={[
                { value: "after", label: t("callsp.start.after") },
                { value: "once", label: t("callsp.start.once") },
              ]}
              onValueChange={(v) => put("calls.recordStart", v)}
            />
          </SettingsRow>
        </>
      )}
      <SettingsRow label={t("callsp.keep.label")} description={t("callsp.keep.hint")}>
        <SettingsSelect
          label={t("callsp.keep.label")}
          value={value("calls.keepDays") ?? "30"}
          options={keepChoices.map((n) => ({ value: String(n), label: t("callsp.keep.days", { count: n }) }))}
          onValueChange={(v) => put("calls.keepDays", v)}
        />
      </SettingsRow>
      {asking && notice && <NoticeDialog notice={notice} onClose={() => setAsking(false)} onChanged={q.reload} />}
    </>
  )
}

function noticeText(notice: CallNotice, language: string, transcribe: string | undefined): string {
  if (notice.scope === "off") return t("callsp.notice.off")
  if (notice.scope === "waits") return t("callsp.notice.waits")
  if (notice.own) return t("callsp.notice.onOwn")
  return t("callsp.notice.on", { phrase: phraseOf(notice.phrases, language, transcribe) })
}

function OwnPhrase({ own, onChanged }: { own: boolean; onChanged: () => void }) {
  const [recording, setRecording] = useState(false)
  const [error, setError] = useState<string>()
  const stop = useRef<() => void>(undefined)
  const finish = useRef<() => void>(undefined)
  const player = useRef<HTMLAudioElement>(undefined)
  const gone = useRef(false)
  useEffect(() => {
    gone.current = false
    return () => {
      gone.current = true
      stop.current?.()
      player.current?.pause()
    }
  }, [])
  const play = () =>
    void attempt(async () => {
      player.current?.pause()
      const audio = new Audio(`${SOUND_PATH}?at=${Date.now()}`)
      player.current = audio
      await audio.play()
    })
  const save = (blocks: readonly Float32Array[], rate: number) => {
    callsNoticePhraseSet({ sound: toBase64(phraseWav(blocks, rate)) }).then(
      () => {
        announce(t("callsp.notice.own.saved"))
        onChanged()
      },
      (e: unknown) =>
        setError(e instanceof ApiError && e.status === 422 ? t("callsp.notice.own.error.invalid") : errorText(e)),
    )
  }
  const record = async () => {
    const blocks: Float32Array[] = []
    let rate = 0
    let taken = 0
    setError(undefined)
    const { startCapture } = await import("../../lib/voice-capture")
    if (gone.current) return
    setRecording(true)
    const end = startCapture({
      noiseSuppression: true,
      onSamples: (samples, at) => {
        rate = at
        blocks.push(samples)
        taken += samples.length
        if (taken >= at * PHRASE_SECONDS) finish.current?.()
      },
      onEnd: (why) => {
        stop.current = undefined
        finish.current = undefined
        if (gone.current) return
        setRecording(false)
        if (why !== "stopped") setError(t("callsp.notice.own.error.denied"))
      },
    })
    stop.current = end
    finish.current = () => {
      end()
      save(blocks, rate || PHRASE_RATE)
    }
  }
  const remove = () =>
    void attempt(async () => {
      await callsNoticePhraseDelete()
      onChanged()
    })
  return (
    <SettingsRow
      label={t("callsp.notice.own.label")}
      description={
        <>
          {t("callsp.notice.own.hint")}
          <ErrorLine text={error} />
        </>
      }
    >
      {recording ? (
        <Button size="sm" variant="primary" onClick={() => finish.current?.()}>
          {t("callsp.notice.own.stop")}
        </Button>
      ) : (
        <>
          <Button size="sm" onClick={play}>
            {t("callsp.notice.play")}
          </Button>
          <Button size="sm" onClick={() => void attempt(record)}>
            {t("callsp.notice.own.record")}
          </Button>
          {own && (
            <Button size="sm" onClick={remove}>
              {t("callsp.notice.own.remove")}
            </Button>
          )}
        </>
      )}
    </SettingsRow>
  )
}

function NoticeDialog({
  notice,
  onClose,
  onChanged,
}: {
  notice: CallNotice
  onClose: () => void
  onChanged: () => void
}) {
  const [scope, setScope] = useState<Exclude<NoticeScope, "on">>(notice.scope === "off" ? "off" : "waits")
  const [accepted, setAccepted] = useState(false)
  const [busy, setBusy] = useState(false)
  const box = useId()
  const turnOff = () => {
    setBusy(true)
    void attempt(async () => {
      await callsNoticeSet({ scope, version: notice.version, accepted })
      onChanged()
      onClose()
    }).finally(() => setBusy(false))
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("callsp.notice.dialog.title")}
        footer={
          <>
            <Button variant="primary" onClick={onClose}>
              {t("callsp.notice.dialog.keep")}
            </Button>
            <Button variant="danger" disabled={!accepted || busy} onClick={turnOff}>
              {t("callsp.notice.dialog.off")}
            </Button>
          </>
        }
      >
        <div className="grid min-w-0 gap-3 text-sm">
          <RadioGroup
            aria-label={t("callsp.notice.dialog.scope")}
            value={scope}
            onValueChange={(v) => {
              setScope(v === "off" ? "off" : "waits")
              setAccepted(false)
            }}
          >
            <RadioGroupItem value="waits" label={t("callsp.notice.dialog.waits")} />
            <RadioGroupItem value="off" label={t("callsp.notice.dialog.every")} />
          </RadioGroup>
          <p>{t("callsp.notice.dialog.effect")}</p>
          <p>{t("callsp.notice.dialog.law")}</p>
          <div>
            <p>{t("callsp.notice.dialog.allowed.title")}</p>
            <ul className="list-disc ps-5">
              <li>{t("callsp.notice.dialog.allowed.automations")}</li>
              <li>{t("callsp.notice.dialog.allowed.placed")}</li>
              <li>{t("callsp.notice.dialog.allowed.law")}</li>
            </ul>
          </div>
          <p>{t("callsp.notice.dialog.kind")}</p>
          <p>{t("callsp.notice.dialog.limits")}</p>
          <div className="flex min-w-0 items-start gap-2">
            <Checkbox id={box} checked={accepted} onCheckedChange={(v) => setAccepted(v === true)} />
            <label htmlFor={box} className="min-w-0">
              {t("callsp.notice.dialog.accept")}
            </label>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}
