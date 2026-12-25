import { Button, Dialog, DialogContent, Field, Input, SettingsSelect, StatusLabel, Switch } from "@popcan/ui"
import { useState } from "react"
import type { CallsOverview, NumbersLine, NumbersOverview } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { navigate } from "../../lib/router"
import { usePhone } from "../../shell/phone"
import type { SoundCheck } from "../../lib/phone"
import { addressProblem, portProblem, voiceLines } from "../calls/calls-model"
import { limitsPath } from "../settings/send-limits-model"
import { OpenRow, Quiet, Row, Rows, Section, soft, Wrong, type Settings, touch } from "./bits"

type Sound = CallsOverview["sound"]

const auto = "auto"
const none = "none"

const option = (l: NumbersLine) => ({ value: l.id, label: l.label.trim() ? `${l.label}, ${l.number}` : l.number })

const soundSays = (sound: Sound) =>
  t(
    !sound
      ? "numbers.calling.sound.unchecked"
      : sound.works
        ? "numbers.calling.sound.works"
        : "numbers.calling.sound.bad",
  )

export function callingSays(settings: Settings, sound: Sound): string {
  const spam = settings.value("numbers.blockSpam") === "true"
  return `${t(spam ? "numbers.calling.says.blocked" : "numbers.calling.says.letIn")}. ${t("numbers.calling.sound.label")}: ${soundSays(sound)}`
}

export function CallingSection({
  settings,
  overview,
  calls,
  hideTitle,
  onChanged,
  onSound,
}: {
  settings: Settings
  overview: NumbersOverview
  calls: CallsOverview
  hideTitle: boolean
  onChanged: () => void
  onSound: () => void
}) {
  const voice = voiceLines(calls.routes)
  const outgoing = settings.value("calls.outgoingLine") ?? ""
  const speaking = overview.lines.filter((l) => voice.includes(l.id))
  const put = (key: string, value: string) => void settings.put(key, value).then((ok) => ok && onChanged())
  return (
    <Section part="calling" title={t("numbers.calling.title")} lead={t("numbers.calling.lead")} hideTitle={hideTitle}>
      <Rows>
        <Row label={t("numbers.calling.spam.label")} description={t("numbers.calling.spam.about")}>
          <Switch
            aria-label={t("numbers.calling.spam.label")}
            checked={settings.value("numbers.blockSpam") === "true"}
            onCheckedChange={(on) => put("numbers.blockSpam", String(on))}
          />
        </Row>
        {speaking.length > 0 && (
          <Row label={t("numbers.calling.outgoing.label")} description={t("numbers.calling.outgoing.about")}>
            <SettingsSelect
              label={t("numbers.calling.outgoing.label")}
              value={voice.includes(outgoing) ? outgoing : auto}
              onValueChange={(v) => put("calls.outgoingLine", v === auto ? "" : v)}
              options={[{ value: auto, label: t("numbers.calling.outgoing.auto") }, ...speaking.map(option)]}
            />
          </Row>
        )}
        <Row label={t("numbers.calling.signup.label")} description={t("numbers.calling.signup.about")}>
          <SettingsSelect
            label={t("numbers.calling.signup.label")}
            value={overview.signupLine || none}
            onValueChange={(v) => put("numbers.signupLine", v === none ? "" : v)}
            options={[
              { value: none, label: t("numbers.calling.signup.none") },
              ...overview.lines.filter((l) => l.caps.includes("sms")).map(option),
            ]}
          />
        </Row>
        <OpenRow
          label={t("numbers.calling.agents.label")}
          description={t("numbers.calling.agents.about")}
          onClick={() => navigate(limitsPath)}
        />
        <OpenRow
          label={t("numbers.calling.sound.label")}
          description={t("numbers.calling.sound.about")}
          value={calls.sound?.works === false ? undefined : soundSays(calls.sound)}
          warning={calls.sound?.works === false ? soundSays(calls.sound) : undefined}
          onClick={onSound}
        />
      </Rows>
    </Section>
  )
}

export function SoundDialog({
  settings,
  sound,
  onClose,
  onChanged,
}: {
  settings: Settings
  sound: Sound
  onClose: () => void
  onChanged: () => void
}) {
  const phone = usePhone()
  const [result, setResult] = useState<SoundCheck | "running">()
  const [draft, setDraft] = useState<{ port?: string; address?: string }>({})
  const [busy, setBusy] = useState(false)
  const stored = {
    port: settings.value("calls.soundPort") ?? "",
    address: settings.value("calls.publicAddress") ?? "",
  }
  const port = (draft.port ?? stored.port).trim()
  const address = (draft.address ?? stored.address).trim()
  const portBad = portProblem(port)
  const addressBad = addressProblem(address)
  const changed = port !== stored.port || address !== stored.address
  const shown = result ?? (sound ? (sound.works ? "ok" : "media") : undefined)
  const check = () => {
    setResult("running")
    void phone.check().then((r) => {
      setResult(r)
      onChanged()
    })
  }
  const save = async () => {
    setBusy(true)
    const ok =
      (port === stored.port || (await settings.put("calls.soundPort", port))) &&
      (address === stored.address || (await settings.put("calls.publicAddress", address)))
    setBusy(false)
    onChanged()
    if (!ok) return
    setDraft({})
    setResult(undefined)
  }
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        className={touch}
        title={t("numbers.calling.sound.label")}
        description={t("numbers.sound.about")}
        footer={
          <>
            <Button onClick={onClose}>{t("common.action.close")}</Button>
            <Button
              variant="neutral"
              loading={busy}
              disabled={!changed || portBad || addressBad}
              onClick={() => void save()}
            >
              {t("common.action.save")}
            </Button>
          </>
        }
      >
        <div className="grid gap-5 pt-2">
          <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-3 border-y border-border py-4">
            <div role="status" className="min-w-0 flex-1 basis-52">
              {shown === undefined && <Quiet>{t("numbers.sound.never")}</Quiet>}
              {shown === "running" && <StatusLabel status="busy">{t("numbers.sound.checking")}</StatusLabel>}
              {shown === "ok" && (
                <StatusLabel status="ok">
                  {result === "ok" ? t("numbers.sound.ok") : t("numbers.calling.sound.works")}
                </StatusLabel>
              )}
              {shown === "media" && <Wrong>{t("numbers.sound.none", { port: stored.port })}</Wrong>}
              {shown === "failed" && <Wrong>{t("numbers.sound.portUsed", { port: stored.port })}</Wrong>}
              {shown === "offline" && <Wrong tone="warn">{t("numbers.sound.offline")}</Wrong>}
            </div>
            <Button {...soft} disabled={changed || shown === "running" || !phone.snapshot.connected} onClick={check}>
              {shown === undefined ? t("numbers.sound.check") : t("numbers.sound.again")}
            </Button>
          </div>
          <Field
            label={t("numbers.sound.port")}
            description={t("numbers.sound.portAbout")}
            error={portBad ? t("numbers.sound.portBad") : undefined}
          >
            <Input
              dir="ltr"
              inputMode="numeric"
              maxLength={5}
              value={draft.port ?? stored.port}
              onChange={(e) => setDraft((d) => ({ ...d, port: e.target.value }))}
            />
          </Field>
          <Field
            label={t("numbers.sound.address")}
            description={t("numbers.sound.addressAbout")}
            error={addressBad ? t("numbers.sound.addressBad") : undefined}
          >
            <Input
              dir="ltr"
              maxLength={253}
              autoCapitalize="none"
              spellCheck={false}
              value={draft.address ?? stored.address}
              onChange={(e) => setDraft((d) => ({ ...d, address: e.target.value }))}
            />
          </Field>
        </div>
      </DialogContent>
    </Dialog>
  )
}
