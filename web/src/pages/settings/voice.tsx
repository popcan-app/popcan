import { Callout, Input, MoreMenu, SegmentedControl, SegmentedControlItem, Slider } from "@popcan/ui"
import { useMemo, useState } from "react"
import {
  voiceInstall,
  voiceRemove,
  voiceStatus,
  type VoiceInstall,
  type VoiceSide,
  type VoiceStatus,
} from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { attempt, ErrorLine, useAct } from "../../lib/act"
import { captureBlock, capturePage } from "../../lib/secure-context"
import type { Settings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import type { BodyProps } from "./body"
import { useHead } from "./head"
import { ShortcutRow } from "./keyboard"
import { Phrases } from "./phrases"
import { Act, Ask, Group, PageRow, Row, SettingFlip, SettingPick } from "./quiet"

function OwnVoice({ s }: { s: Settings }) {
  const value = s.get("voice.ttsVoice")
  const label = t("settings.voice.ttsVoice.label")
  return (
    <Row label={label} hint={t("settings.voice.ttsVoice.description")}>
      <Input
        aria-label={label}
        key={value}
        defaultValue={value}
        placeholder={t("settings.voice.ttsVoice.own")}
        disabled={!s.ready}
        dir="ltr"
        spellCheck={false}
        autoComplete="off"
        className="w-52 max-w-full max-md:min-h-11 max-md:w-40"
        onBlur={(e) => {
          const next = e.currentTarget.value.trim()
          if (next !== value) void attempt(() => s.put("voice.ttsVoice", next))
        }}
      />
    </Row>
  )
}

const seconds = (ms: number) => t("settings.voice.endOfSpeech.value", { seconds: ms / 1000 })

function EndOfSpeech({ s }: { s: Settings }) {
  const stored = Number(s.get("voice.endOfSpeechMs"))
  const [moving, setMoving] = useState<number | null>(null)
  const shown = moving ?? (Number.isInteger(stored) && stored > 0 ? stored : 700)
  return (
    <Row label={t("settings.voice.endOfSpeech.label")} hint={t("settings.voice.endOfSpeech.description")}>
      <Slider
        aria-label={t("settings.voice.endOfSpeech.label")}
        className="w-40 max-md:w-28"
        min={250}
        max={1500}
        step={50}
        value={[shown]}
        disabled={!s.ready}
        onValueChange={([next]) => setMoving(next ?? shown)}
        onValueCommit={([next]) =>
          void attempt(() => s.put("voice.endOfSpeechMs", String(next ?? shown))).then(() => setMoving(null))
        }
        valueText={seconds}
      />
      <output aria-hidden className="w-12 text-end text-sm text-muted-foreground tabular-nums">
        {seconds(shown)}
      </output>
    </Row>
  )
}

export const PROBLEM_KEYS = {
  unset: "settings.voice.problem.unset",
  external: "settings.voice.problem.external",
  key: "settings.voice.problem.key",
  cloud: "settings.voice.problem.cloud",
} as const satisfies Record<NonNullable<VoiceSide["problem"]>, MessageKey>

/** Which model does a job, or what is missing, and whether its work leaves this server. */
export function SideRow({
  side,
  label,
  leaves,
}: {
  side: Pick<VoiceSide, "problem" | "model" | "connection" | "ready" | "local" | "address">
  label: string
  leaves: MessageKey
}) {
  const out = side.ready && !side.local && side.address
  return (
    <Row
      label={label}
      hint={
        <>
          {side.problem
            ? t(PROBLEM_KEYS[side.problem])
            : t("settings.voice.side.uses", { model: side.model ?? "", connection: side.connection ?? "" })}
          {out && <span className="block text-warn">{t(leaves, { host: out })}</span>}
        </>
      }
    />
  )
}

function installText(i: VoiceInstall): string {
  if (i.state === "installing") return t(`settings.voice.install.step.${i.step ?? "server"}`)
  if (i.state === "failed") return t(`settings.voice.install.failed.${i.error ?? "server"}`)
  return t(`settings.voice.install.state.${i.state}`)
}

function LocalVoice({ status, onChanged }: { status: VoiceStatus | undefined; onChanged: () => void }) {
  const { busy, error, act } = useAct(onChanged)
  const [asked, setAsked] = useState<"server" | "models">()
  const install = status?.install
  const installing = install?.state === "installing"
  const there = install !== undefined && !installing && install.state !== "none" && install.state !== "unavailable"
  return (
    <>
      <Row
        label={t("settings.voice.install.label")}
        hint={
          <>
            {t("settings.voice.install.description")}
            <ErrorLine text={error} />
          </>
        }
        value={install && <span role="status">{installText(install)}</span>}
      >
        {install && !there && install.state !== "unavailable" && (
          <Act loading={busy !== undefined || installing} onClick={() => act("install", () => voiceInstall())}>
            {t("settings.voice.install.button")}
          </Act>
        )}
        {there && (
          <MoreMenu
            label={t("settings.voice.install.more")}
            className="max-md:size-11"
            disabled={busy !== undefined}
            items={[
              {
                id: "again",
                label: t("settings.voice.install.again"),
                onSelect: () => act("install", () => voiceInstall()),
              },
              {
                id: "remove",
                label: t("settings.voice.install.remove"),
                separated: true,
                onSelect: () => setAsked("server"),
              },
              {
                id: "models",
                label: t("settings.voice.install.removeModels"),
                tone: "danger",
                onSelect: () => setAsked("models"),
              },
            ]}
          />
        )}
      </Row>
      <Ask
        open={asked !== undefined}
        onClose={() => setAsked(undefined)}
        title={t("settings.voice.install.removeQuestion")}
        description={t(
          asked === "models" ? "settings.voice.install.removeModelsHint" : "settings.voice.install.removeHint",
        )}
        confirm={t("settings.voice.install.remove")}
        tone="danger"
        onConfirm={() => act("remove", () => voiceRemove(asked === "models" ? { models: true } : undefined))}
      />
    </>
  )
}

export function Voice({ s }: BodyProps) {
  useHead(useMemo(() => ({ description: t("settings.voice.roles") }), []))
  const q = useQuery("voice-settings-status", () => voiceStatus(), 3000)
  const status = q.data
  const insecure = captureBlock(capturePage()) === "insecure"
  const modeLabel = t("settings.voice.mode.label")
  return (
    <>
      {insecure && (
        <Callout tone="warn" role="status" title={t("a11y.voice.error.insecure")}>
          {t("settings.voice.insecure")}
        </Callout>
      )}
      <Group title={t("settings.voice.server.title")}>
        <LocalVoice status={status} onChanged={q.reload} />
        {status && (
          <>
            <SideRow side={status.listen} label={t("settings.voice.listen")} leaves="settings.voice.leaves.audio" />
            <SideRow side={status.speak} label={t("settings.voice.speak")} leaves="settings.voice.leaves.text" />
          </>
        )}
        <PageRow page="agents/models" hint={t("settings.voice.models")} />
        <SettingFlip
          s={s}
          k="voice.cloud"
          label={t("settings.voice.cloud.label")}
          hint={t("settings.voice.cloud.description")}
          saved={q.reload}
        />
      </Group>
      <Group title={t("settings.voice.listening.title")}>
        <Row label={modeLabel}>
          <SegmentedControl
            aria-label={modeLabel}
            value={s.get("voice.mode")}
            onValueChange={(v) => v && void attempt(() => s.put("voice.mode", v))}
          >
            {(["pushToTalk", "conversation"] as const).map((m) => (
              <SegmentedControlItem key={m} value={m} disabled={!s.ready} className="max-md:min-h-11">
                {t(`settings.voice.mode.${m}`)}
              </SegmentedControlItem>
            ))}
          </SegmentedControl>
        </Row>
        <SettingPick
          s={s}
          k="voice.language"
          label={t("settings.voice.language.label")}
          hint={t("settings.voice.language.description")}
          options={[
            ["en", t("settings.voice.language.en")],
            ["auto", t("settings.voice.language.auto")],
          ]}
        />
        <EndOfSpeech s={s} />
        <SettingFlip
          s={s}
          k="voice.noiseSuppression"
          label={t("settings.voice.noiseSuppression.label")}
          hint={t("settings.voice.noiseSuppression.description")}
        />
        <SettingFlip
          s={s}
          k="voice.intent"
          label={t("settings.voice.intent.label")}
          hint={t("settings.voice.intent.description")}
        />
      </Group>
      <Group title={t("settings.voice.speaking.title")}>
        <SettingFlip
          s={s}
          k="voice.speakReplies"
          label={t("settings.voice.speakReplies.label")}
          hint={t("settings.voice.speakReplies.description")}
        />
        <OwnVoice s={s} />
      </Group>
      <Group title={t("settings.voice.shortcuts.title")} description={t("settings.voice.keys.description")}>
        <ShortcutRow s={s} k="voice.keys.talk" label={t("settings.voice.keys.talk")} />
        <ShortcutRow s={s} k="voice.keys.stop" label={t("settings.voice.keys.stop")} />
      </Group>
      <Phrases />
    </>
  )
}
