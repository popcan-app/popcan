import { A11yModeBadge, Button, Input, SettingsGroup, SettingsNote, SettingsRow, Slider } from "@popcan/ui"
import { Accessibility as AccessibilityIcon, Ear, Eye, Keyboard, Mic, Type } from "lucide-react"
import { useId, useState, type ReactNode } from "react"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { parseShortcut, SHORTCUT_ACTIONS } from "../lib/a11y-keys"
import { PROFILES, profileSettings, type Profile } from "../lib/a11y-profiles"
import { announce } from "../lib/announcer"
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

const PROFILE_ICONS: Record<Profile, ReactNode> = {
  screenReader: <Ear aria-hidden />,
  switch: <Eye aria-hidden />,
  voice: <Mic aria-hidden />,
  largeText: <Type aria-hidden />,
}

function Profiles({ s, guarded, done }: { s: Settings; guarded: Guarded; done: () => void }) {
  const id = useId()
  const use = (p: Profile) =>
    void guarded(async () => {
      for (const [k, v] of Object.entries(profileSettings(p))) await s.put(k, v)
      done()
      announce(t("settings.accessibility.profile.applied", { profile: t(`settings.accessibility.profile.${p}.label`) }))
    })
  return (
    <SettingsGroup title={t("settings.accessibility.profile.title")}>
      <SettingsNote icon={<AccessibilityIcon />}>{t("settings.accessibility.profile.description")}</SettingsNote>
      <ul className="grid min-w-0 grid-cols-[repeat(auto-fit,minmax(min(14rem,100%),1fr))] gap-3 p-3">
        {PROFILES.map((p) => (
          <li key={p} className="grid min-w-0 content-start gap-1.5">
            <Button variant="flat" disabled={!s.ready} aria-describedby={`${id}-${p}`} onClick={() => use(p)}>
              {PROFILE_ICONS[p]}
              {t(`settings.accessibility.profile.${p}.label`)}
            </Button>
            <p id={`${id}-${p}`} className="text-xs text-muted-foreground">
              {t(`settings.accessibility.profile.${p}.description`)}
            </p>
          </li>
        ))}
      </ul>
    </SettingsGroup>
  )
}

function ShortcutField({ s, k, label, guarded }: { s: Settings; k: string; label: string; guarded: Guarded }) {
  const value = s.get(k)
  const [bad, setBad] = useState(false)
  const errorId = useId()
  return (
    <div className="grid min-w-0 justify-items-end gap-1">
      <Input
        aria-label={label}
        aria-invalid={bad || undefined}
        aria-describedby={bad ? errorId : undefined}
        key={value}
        defaultValue={value}
        disabled={!s.ready}
        dir="ltr"
        spellCheck={false}
        autoComplete="off"
        className="w-40 max-w-full font-mono"
        onBlur={(e) => {
          const next = e.currentTarget.value.trim()
          const ok = next === "" || parseShortcut(next) !== undefined
          setBad(!ok)
          if (ok && next !== value) void guarded(() => s.put(k, next))
        }}
      />
      {bad ? (
        <p id={errorId} className="text-xs text-destructive">
          {t("settings.accessibility.keys.invalid")}
        </p>
      ) : null}
    </div>
  )
}

const LIMITS = ["tree", "olderImage", "visible", "voice", "gestures", "motion", "tested"] as const

function Statement() {
  return (
    <SettingsGroup title={t("settings.accessibility.statement.title")}>
      <div className="grid min-w-0 gap-2 px-3 py-2 text-sm">
        <p>{t("settings.accessibility.statement.intro")}</p>
        <ul className="grid list-disc gap-1 ps-5 text-muted-foreground">
          {LIMITS.map((l) => (
            <li key={l}>{t(`settings.accessibility.statement.limit.${l}`)}</li>
          ))}
        </ul>
      </div>
    </SettingsGroup>
  )
}

export function Accessibility({ s, guarded }: { s: Settings; guarded: Guarded }) {
  const shell = useShellStatus()
  const panel = (k: string) => (v: string) => void guarded(() => s.put(k, v).then(shell.reload))
  return (
    <>
      <Profiles s={s} guarded={guarded} done={shell.reload} />
      <SettingsGroup title={t("settings.accessibility.mode.title")}>
        <SettingsRow
          label={t("settings.accessibility.mode.label")}
          description={t("settings.accessibility.mode.description")}
        >
          <span className="flex min-w-0 flex-wrap items-center justify-end gap-2">
            {s.get("a11y.mode") === "on" ? <A11yModeBadge {...kitProps.a11yModeBadge} /> : null}
            <Toggle s={s} k="a11y.mode" label={t("settings.accessibility.mode.label")} onChange={panel("a11y.mode")} />
          </span>
        </SettingsRow>
        <SettingsRow
          label={t("settings.accessibility.view.label")}
          description={t("settings.accessibility.view.description")}
        >
          <Choice
            s={s}
            k="a11y.view"
            label={t("settings.accessibility.view.label")}
            onChange={panel("a11y.view")}
            options={[
              ["video", t("a11y.view.video")],
              ["text", t("a11y.view.text")],
              ["both", t("a11y.view.both")],
            ]}
          />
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
      </SettingsGroup>
      <SettingsGroup title={t("settings.accessibility.keys.title")}>
        <SettingsNote icon={<Keyboard />}>{t("settings.accessibility.keys.description")}</SettingsNote>
        {SHORTCUT_ACTIONS.map((a) => (
          <SettingsRow key={a} label={t(`a11y.shortcut.${a}`)}>
            <ShortcutField s={s} k={`a11y.keys.${a}`} label={t(`a11y.shortcut.${a}`)} guarded={guarded} />
          </SettingsRow>
        ))}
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
      <Statement />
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
