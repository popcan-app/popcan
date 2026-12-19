import { Button, Input, SettingsGroup, SettingsNote, SettingsRow, Slider } from "@popcan/ui"
import { Mic } from "lucide-react"
import { useState } from "react"
import { t } from "../i18n"
import type { Settings } from "../lib/settings"
import { useShellStatus } from "../shell/status"
import { Choice, Seg, Toggle, type Guarded } from "./settings-parts"

const TOAST_SECONDS = [5, 10, 30] as const
const RELEASE_KEYS = ["ctrlBracket", "ctrlBackquote", "ctrlPeriod"] as const

function Text({
  s,
  k,
  label,
  guarded,
  placeholder,
  wide,
}: {
  s: Settings
  k: string
  label: string
  guarded: Guarded
  placeholder?: string
  wide?: boolean
}) {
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
      className={wide ? "w-80 max-w-full" : "w-60 max-w-full"}
      onBlur={(e) => {
        const next = e.currentTarget.value.trim()
        if (next !== value) void guarded(() => s.put(k, next))
      }}
    />
  )
}

export function Accessibility({ s, guarded }: { s: Settings; guarded: Guarded }) {
  const shell = useShellStatus()
  const panel = (k: string) => (v: string) => void guarded(() => s.put(k, v).then(shell.reload))
  return (
    <>
      <SettingsGroup title={t("settings.accessibility.mode.title")}>
        <SettingsRow
          label={t("settings.accessibility.mode.label")}
          description={t("settings.accessibility.mode.description")}
        >
          <Toggle s={s} k="a11y.mode" label={t("settings.accessibility.mode.label")} onChange={panel("a11y.mode")} />
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.accessibility.display.title")}>
        <SettingsRow
          label={t("settings.accessibility.density.label")}
          description={t("settings.accessibility.density.description")}
        >
          <Choice
            s={s}
            k="a11y.density"
            label={t("settings.accessibility.density.label")}
            onChange={panel("a11y.density")}
            options={[
              ["compact", t("settings.accessibility.density.compact")],
              ["comfortable", t("settings.accessibility.density.comfortable")],
              ["large", t("settings.accessibility.density.large")],
            ]}
          />
        </SettingsRow>
        <SettingsRow
          label={t("settings.accessibility.contrast.label")}
          description={t("settings.accessibility.contrast.description")}
        >
          <Choice
            s={s}
            k="a11y.contrast"
            label={t("settings.accessibility.contrast.label")}
            onChange={panel("a11y.contrast")}
            options={[
              ["system", t("settings.accessibility.contrast.system")],
              ["standard", t("settings.accessibility.contrast.standard")],
              ["more", t("settings.accessibility.contrast.more")],
            ]}
          />
        </SettingsRow>
        <SettingsRow
          label={t("settings.accessibility.reduceMotion.label")}
          description={t("settings.accessibility.reduceMotion.description")}
        >
          <Choice
            s={s}
            k="a11y.reduceMotion"
            label={t("settings.accessibility.reduceMotion.label")}
            onChange={panel("a11y.reduceMotion")}
            options={[
              ["system", t("settings.accessibility.reduceMotion.system")],
              ["on", t("settings.accessibility.reduceMotion.on")],
              ["off", t("settings.accessibility.reduceMotion.off")],
            ]}
          />
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.accessibility.time.title")}>
        <SettingsRow
          label={t("settings.accessibility.toastTimeout.label")}
          description={t("settings.accessibility.toastTimeout.description")}
        >
          <Choice
            s={s}
            k="a11y.toastTimeout"
            label={t("settings.accessibility.toastTimeout.label")}
            onChange={panel("a11y.toastTimeout")}
            options={[
              ...TOAST_SECONDS.map(
                (n) => [String(n), t("settings.accessibility.toastTimeout.seconds", { count: n })] as const,
              ),
              ["never", t("settings.accessibility.toastTimeout.never")],
            ]}
          />
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.accessibility.keyboard.title")}>
        <SettingsRow
          label={t("settings.accessibility.releaseKey.label")}
          description={t("settings.accessibility.releaseKey.description")}
        >
          <Choice
            s={s}
            k="a11y.releaseKey"
            label={t("settings.accessibility.releaseKey.label")}
            onChange={panel("a11y.releaseKey")}
            options={RELEASE_KEYS.map((k) => [k, t(`a11y.key.${k}`)] as const)}
          />
        </SettingsRow>
        <SettingsRow
          label={t("settings.accessibility.forwardTab.label")}
          description={t("settings.accessibility.forwardTab.description")}
        >
          <Toggle
            s={s}
            k="a11y.forwardTab"
            label={t("settings.accessibility.forwardTab.label")}
            onChange={panel("a11y.forwardTab")}
          />
        </SettingsRow>
        <SettingsRow
          label={t("settings.accessibility.fullResolution.label")}
          description={t("settings.accessibility.fullResolution.description")}
        >
          <Toggle
            s={s}
            k="a11y.fullResolution"
            label={t("settings.accessibility.fullResolution.label")}
            onChange={panel("a11y.fullResolution")}
          />
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.accessibility.apps.title")}>
        <SettingsRow
          label={t("settings.accessibility.excludePackages.label")}
          description={t("settings.accessibility.excludePackages.description")}
        >
          <Text
            s={s}
            k="a11y.excludePackages"
            label={t("settings.accessibility.excludePackages.label")}
            guarded={guarded}
            placeholder="com.example.bank"
            wide
          />
        </SettingsRow>
      </SettingsGroup>
    </>
  )
}

function ApiKey({ s, guarded }: { s: Settings; guarded: Guarded }) {
  const [draft, setDraft] = useState("")
  const saved = s.def("voice.apiKey")?.isSet ?? false
  const label = t("settings.voice.apiKey.label")
  return (
    <div className="flex max-w-full min-w-0 flex-wrap items-center gap-2">
      <Input
        aria-label={label}
        type="password"
        autoComplete="off"
        value={draft}
        placeholder={saved ? t("settings.voice.apiKey.saved") : undefined}
        disabled={!s.ready}
        className="w-60 max-w-full"
        onChange={(e) => setDraft(e.currentTarget.value)}
        onBlur={() => {
          const next = draft.trim()
          if (next) void guarded(() => s.put("voice.apiKey", next).then(() => setDraft("")))
        }}
      />
      {saved ? (
        <Button size="sm" disabled={!s.ready} onClick={() => void guarded(() => s.reset("voice.apiKey"))}>
          {t("settings.voice.apiKey.remove")}
        </Button>
      ) : null}
    </div>
  )
}

const ms = (value: number) => t("settings.voice.endOfSpeech.value", { ms: value })

function EndOfSpeech({ s, guarded }: { s: Settings; guarded: Guarded }) {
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
          void guarded(() => s.put("voice.endOfSpeechMs", String(next ?? shown))).then(() => setMoving(null))
        }
        valueText={ms}
      />
      <p className="col-span-full text-xs text-muted-foreground">{t("settings.voice.endOfSpeech.description")}</p>
    </div>
  )
}

export function Voice({ s, guarded }: { s: Settings; guarded: Guarded }) {
  return (
    <>
      <SettingsNote icon={<Mic />}>{t("settings.voice.note")}</SettingsNote>
      <SettingsGroup title={t("settings.voice.server.title")}>
        <SettingsRow label={t("settings.voice.endpoint.label")} description={t("settings.voice.endpoint.description")}>
          <Text
            s={s}
            k="voice.endpoint"
            label={t("settings.voice.endpoint.label")}
            guarded={guarded}
            placeholder="http://localhost:8000/v1"
            wide
          />
        </SettingsRow>
        <SettingsRow label={t("settings.voice.apiKey.label")} description={t("settings.voice.apiKey.description")}>
          <ApiKey s={s} guarded={guarded} />
        </SettingsRow>
        <SettingsRow label={t("settings.voice.sttModel.label")}>
          <Text s={s} k="voice.sttModel" label={t("settings.voice.sttModel.label")} guarded={guarded} />
        </SettingsRow>
        <SettingsRow label={t("settings.voice.ttsModel.label")}>
          <Text s={s} k="voice.ttsModel" label={t("settings.voice.ttsModel.label")} guarded={guarded} />
        </SettingsRow>
        <SettingsRow label={t("settings.voice.ttsVoice.label")}>
          <Text s={s} k="voice.ttsVoice" label={t("settings.voice.ttsVoice.label")} guarded={guarded} />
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
        <EndOfSpeech s={s} guarded={guarded} />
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
      </SettingsGroup>
    </>
  )
}
