import { Button, Callout, Input, SettingsGroup, SettingsNote, SettingsRow, Slider } from "@popcan/ui"
import { Mic } from "lucide-react"
import { useState } from "react"
import {
  voiceInstall,
  voiceRemove,
  voiceStatus,
  type VoiceInstall,
  type VoiceSide,
  type VoiceStatus,
} from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { attempt } from "../../lib/act"
import type { Settings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { captureBlock, capturePage } from "../../lib/secure-context"
import { Seg, Toggle } from "./parts"
import { Phrases } from "./repair"
import type { BodyProps } from "./body"
import { ShortcutField } from "./keyboard"

function Text({ s, k, label, placeholder }: { s: Settings; k: string; label: string; placeholder?: string }) {
  const value = s.get(k)
  return (
    <Input
      aria-label={label}
      key={value}
      defaultValue={value}
      placeholder={placeholder}
      disabled={!s.ready}
      dir="ltr"
      spellCheck={false}
      autoComplete="off"
      className="w-60 max-w-full"
      onBlur={(e) => {
        const next = e.currentTarget.value.trim()
        if (next !== value) void attempt(() => s.put(k, next))
      }}
    />
  )
}

const ms = (value: number) => t("settings.voice.endOfSpeech.value", { ms: value })

function EndOfSpeech({ s }: { s: Settings }) {
  const stored = Number(s.get("voice.endOfSpeechMs"))
  const [moving, setMoving] = useState<number | null>(null)
  const shown = moving ?? (Number.isInteger(stored) && stored > 0 ? stored : 700)
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1 px-3 py-2">
      <span className="min-w-0 text-sm leading-snug font-medium">{t("settings.voice.endOfSpeech.label")}</span>
      <output aria-hidden className="text-xs text-muted-foreground tabular-nums">
        {ms(shown)}
      </output>
      <Slider
        aria-label={t("settings.voice.endOfSpeech.label")}
        className="col-span-full"
        min={250}
        max={1500}
        step={50}
        value={[shown]}
        disabled={!s.ready}
        onValueChange={([next]) => setMoving(next ?? shown)}
        onValueCommit={([next]) =>
          void attempt(() => s.put("voice.endOfSpeechMs", String(next ?? shown))).then(() => setMoving(null))
        }
        valueText={ms}
      />
      <p className="col-span-full text-xs text-muted-foreground">{t("settings.voice.endOfSpeech.description")}</p>
    </div>
  )
}

const INSTALL_STEPS = ["server", "start", "models", "connect"] as const

const PROBLEM_KEYS = {
  unset: "settings.voice.problem.unset",
  external: "settings.voice.problem.external",
  key: "settings.voice.problem.key",
  cloud: "settings.voice.problem.cloud",
} as const satisfies Record<NonNullable<VoiceSide["problem"]>, MessageKey>

function sideText(side: VoiceSide): string {
  if (side.problem) return t(PROBLEM_KEYS[side.problem])
  return t("settings.voice.side.uses", { model: side.model ?? "", connection: side.connection ?? "" })
}

function VoiceSideRow({ side, label, leaves }: { side: VoiceSide; label: string; leaves: MessageKey }) {
  return (
    <div className="grid min-w-0 gap-1 px-3 py-2">
      <span className="text-sm leading-snug font-medium">{label}</span>
      <p className="text-xs text-muted-foreground">{sideText(side)}</p>
      {side.ready && !side.local && side.address ? (
        <Callout tone="warn" title={t(leaves, { host: side.address })} />
      ) : null}
    </div>
  )
}

function installText(i: VoiceInstall): string {
  if (i.state === "installing") return t(`settings.voice.install.step.${i.step ?? "server"}`)
  if (i.state === "failed") return t(`settings.voice.install.failed.${i.error ?? "server"}`)
  return t(`settings.voice.install.state.${i.state}`)
}

function LocalVoice({ status, onChanged }: { status: VoiceStatus | undefined; onChanged: () => void }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const install = status?.install
  const run = (f: () => Promise<unknown>) => {
    setBusy(true)
    setError(undefined)
    f()
      .then(onChanged, (err: unknown) => setError(err instanceof Error ? err.message : String(err)))
      .finally(() => setBusy(false))
  }
  const installing = install?.state === "installing"
  const there = install !== undefined && install.state !== "none" && install.state !== "unavailable"
  return (
    <div className="grid min-w-0 gap-2 px-3 py-2">
      <span className="text-sm leading-snug font-medium">{t("settings.voice.install.label")}</span>
      <p className="text-xs text-muted-foreground">{t("settings.voice.install.description")}</p>
      {install ? (
        <p className="text-sm" role="status">
          {installText(install)}
        </p>
      ) : null}
      {installing ? (
        <ol className="flex flex-wrap gap-2 text-xs text-muted-foreground">
          {INSTALL_STEPS.map((step) => (
            <li key={step} aria-current={install.step === step ? "step" : undefined}>
              {t(`settings.voice.install.stepName.${step}`)}
            </li>
          ))}
        </ol>
      ) : null}
      {error ? <p className="text-xs text-destructive">{error}</p> : null}
      <div className="flex flex-wrap gap-2">
        <Button
          size="sm"
          loading={busy || installing}
          disabled={busy || installing || install === undefined || install.state === "unavailable"}
          onClick={() => run(() => voiceInstall())}
        >
          {there ? t("settings.voice.install.again") : t("settings.voice.install.button")}
        </Button>
        {there && !installing ? (
          <>
            <Button size="sm" variant="flat" disabled={busy} onClick={() => run(() => voiceRemove())}>
              {t("settings.voice.install.remove")}
            </Button>
            <Button size="sm" variant="flat" disabled={busy} onClick={() => run(() => voiceRemove({ models: true }))}>
              {t("settings.voice.install.removeModels")}
            </Button>
          </>
        ) : null}
      </div>
    </div>
  )
}

export function Voice({ s }: BodyProps) {
  const q = useQuery("voice-settings-status", () => voiceStatus(), 3000)
  const status = q.data
  const insecure = captureBlock(capturePage()) === "insecure"
  return (
    <>
      {insecure ? (
        <Callout tone="warn" role="status" title={t("a11y.voice.error.insecure")}>
          {t("settings.voice.insecure")}
        </Callout>
      ) : null}
      <SettingsGroup title={t("settings.voice.server.title")}>
        <SettingsNote icon={<Mic />}>{t("settings.voice.roles")}</SettingsNote>
        {status ? (
          <>
            <VoiceSideRow
              side={status.listen}
              label={t("settings.voice.listen")}
              leaves="settings.voice.leaves.audio"
            />
            <VoiceSideRow side={status.speak} label={t("settings.voice.speak")} leaves="settings.voice.leaves.text" />
          </>
        ) : null}
        <LocalVoice status={status} onChanged={q.reload} />
        <SettingsRow label={t("settings.voice.cloud.label")} description={t("settings.voice.cloud.description")}>
          <Toggle
            s={s}
            k="voice.cloud"
            label={t("settings.voice.cloud.label")}
            onChange={(v) => void attempt(() => s.put("voice.cloud", v).then(q.reload))}
          />
        </SettingsRow>
        <SettingsRow label={t("settings.voice.language.label")} description={t("settings.voice.language.description")}>
          <Seg
            s={s}
            k="voice.language"
            label={t("settings.voice.language.label")}
            options={[
              ["en", t("settings.voice.language.en")],
              ["auto", t("settings.voice.language.auto")],
            ]}
          />
        </SettingsRow>
        <SettingsRow label={t("settings.voice.ttsVoice.label")} description={t("settings.voice.ttsVoice.description")}>
          <Text s={s} k="voice.ttsVoice" label={t("settings.voice.ttsVoice.label")} />
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.voice.listening.title")}>
        <SettingsRow label={t("settings.voice.mode.label")}>
          <Seg
            s={s}
            k="voice.mode"
            label={t("settings.voice.mode.label")}
            options={[
              ["pushToTalk", t("settings.voice.mode.pushToTalk")],
              ["conversation", t("settings.voice.mode.conversation")],
            ]}
          />
        </SettingsRow>
        <EndOfSpeech s={s} />
        <SettingsRow
          label={t("settings.voice.noiseSuppression.label")}
          description={t("settings.voice.noiseSuppression.description")}
        >
          <Toggle s={s} k="voice.noiseSuppression" label={t("settings.voice.noiseSuppression.label")} />
        </SettingsRow>
        <SettingsRow
          label={t("settings.voice.speakReplies.label")}
          description={t("settings.voice.speakReplies.description")}
        >
          <Toggle s={s} k="voice.speakReplies" label={t("settings.voice.speakReplies.label")} />
        </SettingsRow>
        <SettingsRow label={t("settings.voice.keys.talk")} description={t("settings.voice.keys.description")}>
          <ShortcutField s={s} k="voice.keys.talk" label={t("settings.voice.keys.talk")} />
        </SettingsRow>
        <SettingsRow label={t("settings.voice.keys.stop")}>
          <ShortcutField s={s} k="voice.keys.stop" label={t("settings.voice.keys.stop")} />
        </SettingsRow>
      </SettingsGroup>
      <Phrases s={s} />
    </>
  )
}
