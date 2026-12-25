import { Button, Callout, Field, Input, SettingsGroup, SettingsNote, SettingsRow } from "@popcan/ui"
import { Mic, Wrench } from "lucide-react"
import { useRef, useState, type ChangeEvent, type FormEvent } from "react"
import {
  a11yFixDelete,
  a11yFixes,
  a11yFixesDelete,
  a11yFixesExport,
  a11yFixesImport,
  a11yGuessesForget,
  a11yStatus,
  voicePhraseAdd,
  voicePhraseDelete,
  voicePhrases,
  voicePhrasesForget,
  type A11yBundle,
  type A11yFix,
  type A11ySide,
} from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { attempt, ErrorLine, errorText } from "../../lib/act"
import { ConfirmDelete } from "../../lib/confirm-delete"
import { announce } from "../../lib/announcer"
import { Loaded } from "../../lib/loaded"
import type { Settings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { useVoice } from "../../lib/use-voice"
import { byApp, FIX_ROLES, roleKey, targetName } from "../repair-model"
import { Toggle } from "./parts"
import { useVoiceReady, VoiceBar } from "../voice-bar"

const PROBLEM_KEYS = {
  unset: "settings.voice.problem.unset",
  external: "settings.voice.problem.external",
  key: "settings.voice.problem.key",
  cloud: "settings.voice.problem.cloud",
} as const satisfies Record<NonNullable<A11ySide["problem"]>, MessageKey>

function SideRow({ side, label }: { side: A11ySide; label: string }) {
  return (
    <div className="grid min-w-0 gap-1 px-3 py-2">
      <span className="text-sm leading-snug font-medium">{label}</span>
      <p className="text-xs text-muted-foreground">
        {side.problem
          ? t(PROBLEM_KEYS[side.problem])
          : t("settings.voice.side.uses", { model: side.model ?? "", connection: side.connection ?? "" })}
      </p>
      {side.ready && !side.local && side.address ? (
        <Callout tone="warn" title={t("settings.accessibility.models.leaves", { host: side.address })} />
      ) : null}
    </div>
  )
}

function fixText(f: A11yFix): string {
  const target = targetName(f.target ?? "")
  switch (f.kind) {
    case "rename":
      return t("settings.accessibility.fixes.rename", { target, name: f.name ?? "" })
    case "hide":
      return t("settings.accessibility.fixes.hide", { target })
    case "role": {
      const role = FIX_ROLES.find((r) => r === f.role)
      return t("settings.accessibility.fixes.role", { target, role: role ? t(roleKey(role)) : (f.role ?? "") })
    }
    case "group":
      return t("settings.accessibility.fixes.group", { count: f.targets?.length ?? 0, name: f.name ?? "" })
  }
  if (f.gesture)
    return t("settings.accessibility.fixes.gesture", {
      phrase: f.phrase ?? "",
      gesture: t(`settings.accessibility.fixes.gestureOf.${f.gesture.kind}`),
    })
  return t("settings.accessibility.fixes.command", { phrase: f.phrase ?? "", target })
}

function download(bundle: A11yBundle) {
  const url = URL.createObjectURL(new Blob([JSON.stringify(bundle, null, 2)], { type: "application/json" }))
  const a = document.createElement("a")
  a.href = url
  a.download = `${bundle.package}.a11y-fixes.json`
  a.click()
  URL.revokeObjectURL(url)
}

function Fixes() {
  const q = useQuery("a11y-fixes", () => a11yFixes())
  const file = useRef<HTMLInputElement>(null)
  const [error, setError] = useState<string>()
  const run = (p: Promise<unknown>) => {
    setError(undefined)
    p.then(q.reload, (e: unknown) => setError(errorText(e)))
  }
  const importFile = (e: ChangeEvent<HTMLInputElement>) => {
    const f = e.currentTarget.files?.[0]
    e.currentTarget.value = ""
    if (!f) return
    setError(undefined)
    f.text()
      .then((text) => a11yFixesImport(JSON.parse(text) as A11yBundle))
      .then((r) => {
        announce(t("settings.accessibility.fixes.imported", { count: r.added }))
        q.reload()
      })
      .catch(() => setError(t("settings.accessibility.fixes.importFailed")))
  }
  const apps = byApp(q.data?.fixes ?? [])
  return (
    <SettingsGroup title={t("settings.accessibility.fixes.title")}>
      <SettingsNote icon={<Wrench />}>{t("settings.accessibility.fixes.description")}</SettingsNote>
      <Loaded q={q}>
        {() =>
          apps.length === 0 ? (
            <p className="px-3 py-2 text-sm text-muted-foreground">{t("settings.accessibility.fixes.empty")}</p>
          ) : null
        }
      </Loaded>
      {apps.map(([pkg, list]) => (
        <section key={pkg} className="grid min-w-0 gap-1 px-3 py-2" aria-label={pkg}>
          <div className="flex min-w-0 flex-wrap items-center justify-between gap-2">
            <h3 className="min-w-0 text-sm font-medium [overflow-wrap:anywhere]">
              {t("settings.accessibility.fixes.app", { app: pkg, count: list.length })}
            </h3>
            <span className="flex flex-wrap gap-2">
              <Button size="sm" variant="flat" onClick={() => run(a11yFixesExport({ package: pkg }).then(download))}>
                {t("settings.accessibility.fixes.export", { app: pkg })}
              </Button>
              <ConfirmDelete
                label={t("settings.accessibility.fixes.deleteApp", { app: pkg })}
                question={t("settings.accessibility.fixes.deleteAppQuestion", { app: pkg })}
                onConfirm={() => run(a11yFixesDelete({ package: pkg }))}
              />
            </span>
          </div>
          <ul className="grid gap-1">
            {list.map((f) => (
              <li key={f.id} className="flex min-w-0 items-center justify-between gap-2 text-sm">
                <span className="min-w-0 [overflow-wrap:anywhere]">{fixText(f)}</span>
                <Button size="sm" variant="flat" onClick={() => run(a11yFixDelete({ id: f.id }))}>
                  {t("settings.accessibility.fixes.delete")}
                </Button>
              </li>
            ))}
          </ul>
        </section>
      ))}
      <div className="grid gap-1 px-3 py-2">
        <input ref={file} type="file" accept="application/json,.json" className="hidden" onChange={importFile} />
        <span>
          <Button size="sm" onClick={() => file.current?.click()}>
            {t("settings.accessibility.fixes.import")}
          </Button>
        </span>
        <ErrorLine text={error} />
      </div>
    </SettingsGroup>
  )
}

/** Fixing apps: the models that guess names and read screens, whether screen contents may leave, and the owner's fixes. */
export function Repair({ s }: { s: Settings }) {
  const q = useQuery("a11y-status", () => a11yStatus())
  const status = q.data
  const put = (k: string) => (v: string) => void attempt(() => s.put(k, v).then(q.reload))
  return (
    <>
      <SettingsGroup title={t("settings.accessibility.repair.title")}>
        <SettingsNote icon={<Wrench />}>{t("settings.accessibility.repair.description")}</SettingsNote>
        {status ? (
          <>
            <SideRow side={status.fast} label={t("settings.accessibility.models.fast")} />
            <SideRow side={status.vision} label={t("settings.accessibility.models.vision")} />
          </>
        ) : null}
        <SettingsRow
          label={t("settings.accessibility.cloud.label")}
          description={t("settings.accessibility.cloud.description")}
        >
          <Toggle s={s} k="a11y.cloud" label={t("settings.accessibility.cloud.label")} onChange={put("a11y.cloud")} />
        </SettingsRow>
        <SettingsRow
          label={t("settings.accessibility.guessLabels.label")}
          description={t("settings.accessibility.guessLabels.description")}
        >
          <Toggle
            s={s}
            k="a11y.guessLabels"
            label={t("settings.accessibility.guessLabels.label")}
            onChange={put("a11y.guessLabels")}
          />
        </SettingsRow>
        <SettingsRow
          label={t("settings.accessibility.recognize.label")}
          description={t("settings.accessibility.recognize.description")}
        >
          <Toggle
            s={s}
            k="a11y.recognize"
            label={t("settings.accessibility.recognize.label")}
            onChange={put("a11y.recognize")}
          />
        </SettingsRow>
        <div className="px-3 py-2">
          <Button
            size="sm"
            variant="flat"
            onClick={() =>
              void attempt(() =>
                a11yGuessesForget().then(() => announce(t("settings.accessibility.guesses.forgotten"))),
              )
            }
          >
            {t("settings.accessibility.guesses.forget")}
          </Button>
        </div>
      </SettingsGroup>
      <Fixes />
    </>
  )
}

function Recorder({ onSaid }: { onSaid: (said: string) => void }) {
  const voice = useVoice({
    onPhrase: (text) => {
      onSaid(text)
      announce(t("a11y.voice.phrase.recorded", { said: text }))
    },
  })
  return (
    <div className="grid gap-1">
      <p className="text-xs text-muted-foreground">{t("settings.voice.phrases.recording")}</p>
      <VoiceBar voice={voice} />
    </div>
  )
}

/** The owner's own ways of saying commands: another word for one, or how speech writes it down for them. */
export function Phrases({ s }: { s: Settings }) {
  const q = useQuery("voice-phrases", () => voicePhrases())
  const { ready } = useVoiceReady()
  const [said, setSaid] = useState("")
  const [means, setMeans] = useState("")
  const [recording, setRecording] = useState(false)
  const [error, setError] = useState<string>()
  const run = (p: Promise<unknown>, done?: string) => {
    setError(undefined)
    p.then(
      () => {
        if (done) announce(done)
        q.reload()
      },
      () => setError(t("settings.voice.phrases.failed")),
    )
  }
  const add = (e: FormEvent) => {
    e.preventDefault()
    if (!said.trim() || !means.trim()) return
    run(
      voicePhraseAdd({ said: said.trim(), means: means.trim() }).then(() => {
        setSaid("")
        setMeans("")
        setRecording(false)
      }),
    )
  }
  const list = q.data?.phrases ?? []
  return (
    <SettingsGroup title={t("settings.voice.phrases.title")}>
      <SettingsNote icon={<Mic />}>{t("settings.voice.phrases.description")}</SettingsNote>
      <SettingsRow label={t("settings.voice.intent.label")} description={t("settings.voice.intent.description")}>
        <Toggle s={s} k="voice.intent" label={t("settings.voice.intent.label")} />
      </SettingsRow>
      {list.length === 0 && !q.loading ? (
        <p className="px-3 py-2 text-sm text-muted-foreground">{t("settings.voice.phrases.empty")}</p>
      ) : (
        <ul className="grid gap-1 px-3 py-2">
          {list.map((p) => (
            <li key={p.id} className="flex min-w-0 items-center justify-between gap-2 text-sm">
              <span className="min-w-0 [overflow-wrap:anywhere]">
                {t("settings.voice.phrases.entry", { said: p.said, means: p.means })}
              </span>
              <Button size="sm" variant="flat" onClick={() => run(voicePhraseDelete({ id: p.id }))}>
                {t("settings.voice.phrases.delete")}
              </Button>
            </li>
          ))}
        </ul>
      )}
      <form className="grid gap-2 px-3 py-2" onSubmit={add}>
        <div className="grid gap-2 sm:grid-cols-2">
          <Field label={t("settings.voice.phrases.said")} error={error}>
            <Input value={said} maxLength={200} onChange={(e) => setSaid(e.target.value)} />
          </Field>
          <Field label={t("settings.voice.phrases.means")}>
            <Input value={means} maxLength={200} onChange={(e) => setMeans(e.target.value)} />
          </Field>
        </div>
        {recording ? <Recorder onSaid={setSaid} /> : null}
        <div className="flex flex-wrap gap-2">
          <Button type="submit" size="sm" disabled={!said.trim() || !means.trim()}>
            {t("settings.voice.phrases.add")}
          </Button>
          {ready ? (
            <Button type="button" size="sm" variant="flat" onClick={() => setRecording((r) => !r)}>
              {t("settings.voice.phrases.record")}
            </Button>
          ) : null}
          <Button
            type="button"
            size="sm"
            variant="flat"
            disabled={list.length === 0}
            onClick={() => run(voicePhrasesForget(), t("settings.voice.phrases.forgotten"))}
          >
            {t("settings.voice.phrases.forget")}
          </Button>
        </div>
      </form>
    </SettingsGroup>
  )
}
