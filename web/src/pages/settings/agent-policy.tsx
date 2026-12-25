import {
  AlertDialog,
  AlertDialogContent,
  Button,
  Callout,
  Input,
  SettingsGroup,
  SettingsNote,
  SettingsRow,
  SettingsSelect,
  Switch,
} from "@popcan/ui"
import { TriangleAlert } from "lucide-react"
import { Fragment, useState, type ReactNode } from "react"
import { sendLimits, settingsPut, type AgentStatus, type SendUsage, type Setting } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { useQuery } from "../../lib/use-query"
import { needsReauth, Reauth } from "../../shell/reauth"
import { currencyCode, parseLimit } from "../agent-model"
import {
  parseDayLimit,
  presetChanges,
  QUESTIONS,
  SEND,
  SPEND,
  WORK,
  type Change,
  type Preset,
} from "./agent-policy-model"
import { CHANNELS, usedText } from "./send-limits-model"

type Save = (key: string, value: string) => void

const errText = (err: unknown) => (err instanceof Error && err.message ? err.message : t("app.error"))

function ValueRow({
  k,
  saved,
  label,
  description,
  parse,
  numeric,
  onSave,
}: {
  k: string
  saved: string
  label: string
  description?: string
  parse: (text: string) => string | undefined
  numeric?: boolean
  onSave: Save
}) {
  const [draft, setDraft] = useState(saved)
  const value = parse(draft)
  return (
    <SettingsRow label={label} description={description}>
      <form
        className="flex min-w-0 items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (value !== undefined) onSave(k, value)
        }}
      >
        <Input
          aria-label={label}
          aria-invalid={value === undefined || undefined}
          inputMode={numeric ? "numeric" : undefined}
          autoComplete="off"
          maxLength={numeric ? 7 : 3}
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          className="w-28"
        />
        <Button type="submit" size="sm" disabled={value === undefined || value === saved}>
          {t("common.action.save")}
        </Button>
      </form>
    </SettingsRow>
  )
}

const DAY_KEYS = { sms: "agents.smsDay", mail: "agents.mailDay" } as const

export function PolicyRows({
  settings,
  status,
  usage,
  error,
  busy,
  onSave,
  onPreset,
}: {
  settings: ReadonlyMap<string, Setting>
  status: AgentStatus | undefined
  usage: SendUsage | undefined
  error?: string
  busy?: boolean
  onSave: Save
  onPreset: (preset: Preset) => void
}) {
  const [warn, setWarn] = useState(false)
  const value = (key: string) => settings.get(key)?.value ?? ""
  const ready = settings.has(WORK)
  const more: Record<string, ReactNode> = {
    [SEND]:
      value(SEND) !== "never" &&
      CHANNELS.map((channel) => {
        const k = DAY_KEYS[channel]
        return (
          <ValueRow
            key={`${k}:${value(k)}`}
            k={k}
            saved={value(k)}
            label={t(`approvals.send.${channel}.day`)}
            description={usedText(usage?.[channel].day, "day")}
            parse={parseDayLimit}
            numeric
            onSave={onSave}
          />
        )
      }),
    [SPEND]: value(SPEND) === "limit" && (
      <>
        <ValueRow
          key={`payment:${value("agents.payLimit")}`}
          k="agents.payLimit"
          saved={value("agents.payLimit")}
          label={t("approvals.payLimit.label")}
          description={t("approvals.payLimit.description")}
          parse={parseLimit}
          numeric
          onSave={onSave}
        />
        <ValueRow
          key={`day:${value("agents.payDayLimit")}`}
          k="agents.payDayLimit"
          saved={value("agents.payDayLimit")}
          label={t("approvals.payDayLimit.label")}
          description={t("approvals.payDayLimit.description")}
          parse={parseLimit}
          numeric
          onSave={onSave}
        />
        <ValueRow
          key={`currency:${value("agents.payCurrency")}`}
          k="agents.payCurrency"
          saved={value("agents.payCurrency")}
          label={t("approvals.payCurrency.label")}
          description={t("approvals.payCurrency.description")}
          parse={currencyCode}
          onSave={onSave}
        />
      </>
    ),
  }
  return (
    <>
      <SettingsGroup title={t("approvals.title")}>
        {error && <Callout tone="danger" icon={<TriangleAlert />} title={error} />}
        <SettingsRow label={t("approvals.work.label")} description={t("approvals.work.description")}>
          <Switch
            aria-label={t("approvals.work.label")}
            disabled={!ready}
            checked={value(WORK) === "true"}
            onCheckedChange={(on) => onSave(WORK, String(on))}
          />
        </SettingsRow>
        <SettingsRow label={t("approvals.preset.label")} description={t("approvals.preset.description")}>
          <div className="flex min-w-0 flex-wrap gap-2">
            <Button size="sm" disabled={!ready || busy} onClick={() => onPreset("ask")}>
              {t("approvals.preset.ask")}
            </Button>
            <Button size="sm" disabled={!ready || busy} onClick={() => onPreset("alone")}>
              {t("approvals.preset.alone")}
            </Button>
          </div>
        </SettingsRow>
        {ready &&
          QUESTIONS.map((q) => (
            <Fragment key={q.key}>
              <SettingsRow label={t(q.label)} description={t(q.description)}>
                <SettingsSelect
                  label={t(q.label)}
                  value={value(q.key)}
                  options={q.answers.map((a) => ({ value: a.value, label: t(a.label) }))}
                  onValueChange={(v) => (q.key === SPEND && v === "limit" ? setWarn(true) : onSave(q.key, v))}
                />
              </SettingsRow>
              {more[q.key]}
            </Fragment>
          ))}
        <SettingsNote icon={<TriangleAlert />}>{t("approvals.tapping")}</SettingsNote>
        <SettingsNote>{t("approvals.narrow")}</SettingsNote>
        <SettingsRow label={t("approvals.expire.label")} description={t("approvals.expire.description")}>
          <span className="text-sm tabular-nums">
            {t("approvals.expire.value", { minutes: status?.approvalMinutes ?? 0 })}
          </span>
        </SettingsRow>
      </SettingsGroup>
      <AlertDialog open={warn} onOpenChange={setWarn}>
        <AlertDialogContent
          {...kitProps.alertDialogContent}
          title={t("approvals.spend.confirm.title")}
          description={t("approvals.spend.confirm.description", {
            payment: value("agents.payLimit"),
            day: value("agents.payDayLimit"),
            currency: value("agents.payCurrency"),
          })}
          confirmLabel={t("approvals.spend.confirm.submit")}
          onConfirm={() => onSave(SPEND, "limit")}
        />
      </AlertDialog>
    </>
  )
}

/** The owner's answers about agents. Only their own session changes them, and some of them only a recent one. */
export function AgentPolicy({
  settings,
  status,
  onSaved,
}: {
  settings: ReadonlyMap<string, Setting>
  status: AgentStatus | undefined
  onSaved: () => void
}) {
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [again, setAgain] = useState<null | (() => void)>(null)
  const usage = useQuery("send-limits", () => sendLimits(), 30_000)
  const apply = async (changes: readonly Change[]) => {
    setError(undefined)
    setBusy(true)
    let done = 0
    try {
      for (const [key, value] of changes) {
        // oxlint-disable-next-line no-await-in-loop
        await settingsPut({ key }, { value })
        done++
      }
    } catch (err) {
      if (needsReauth(err)) setAgain(() => () => void apply(changes.slice(done)))
      else setError(errText(err))
    } finally {
      setBusy(false)
    }
    usage.reload()
    onSaved()
  }
  return (
    <>
      <PolicyRows
        settings={settings}
        status={status}
        usage={usage.data}
        error={error}
        busy={busy}
        onSave={(key, value) => void apply([[key, value]])}
        onPreset={(preset) => void apply(presetChanges(settings, preset))}
      />
      <Reauth open={again !== null} onOpenChange={(open) => !open && setAgain(null)} onDone={() => again?.()} />
    </>
  )
}
