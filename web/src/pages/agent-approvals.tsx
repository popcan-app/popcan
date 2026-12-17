import {
  AlertDialog,
  AlertDialogContent,
  Button,
  Callout,
  Input,
  SettingsGroup,
  SettingsNote,
  SettingsRow,
  Switch,
} from "@popcan/ui"
import { Hand, TriangleAlert } from "lucide-react"
import { useState } from "react"
import { sendLimits, settingsPut, type AgentStatus, type SendUsage, type Setting } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { useQuery } from "../lib/use-query"
import { needsReauth, Reauth } from "../shell/reauth"
import { currencyCode, parseLimit } from "./agent-model"
import { CHANNELS, limitKey, parseSendLimit, PERIODS, usedText } from "./send-limits-model"

type Save = (key: string, value: string) => void

const errText = (err: unknown) => (err instanceof Error && err.message ? err.message : t("app.error"))

function ValueRow({
  k,
  saved,
  label,
  description,
  parse,
  numeric,
  placeholder,
  onSave,
}: {
  k: string
  saved: string
  label: string
  description?: string
  parse: (text: string) => string | undefined
  numeric?: boolean
  placeholder?: string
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
          placeholder={placeholder}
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

export function ApprovalRows({
  settings,
  status,
  error,
  onSave,
}: {
  settings: ReadonlyMap<string, Setting>
  status: AgentStatus | undefined
  error?: string
  onSave: Save
}) {
  const [warn, setWarn] = useState(false)
  const value = (key: string) => settings.get(key)?.value ?? ""
  const ready = settings.has("approvals.auto")
  const pays = value("approvals.pays") === "true"
  const limits = [
    {
      k: "approvals.payLimit",
      label: t("approvals.payLimit.label"),
      description: t("approvals.payLimit.description"),
      parse: parseLimit,
      numeric: true,
    },
    {
      k: "approvals.payDayLimit",
      label: t("approvals.payDayLimit.label"),
      description: t("approvals.payDayLimit.description"),
      parse: parseLimit,
      numeric: true,
    },
    {
      k: "approvals.payCurrency",
      label: t("approvals.payCurrency.label"),
      description: t("approvals.payCurrency.description"),
      parse: currencyCode,
      numeric: false,
    },
  ]
  return (
    <>
      <SettingsGroup title={t("approvals.title")}>
        {error && <Callout tone="danger" icon={<TriangleAlert />} title={error} />}
        <SettingsRow label={t("approvals.auto.label")} description={t("approvals.auto.description")}>
          <Switch
            aria-label={t("approvals.auto.label")}
            disabled={!ready}
            checked={value("approvals.auto") === "true"}
            onCheckedChange={(on) => onSave("approvals.auto", String(on))}
          />
        </SettingsRow>
        <SettingsNote icon={<TriangleAlert />}>{t("approvals.auto.warning")}</SettingsNote>
        <SettingsRow label={t("approvals.pays.label")} description={t("approvals.pays.description")}>
          <Switch
            aria-label={t("approvals.pays.label")}
            disabled={!ready}
            checked={pays}
            onCheckedChange={(on) => (on ? setWarn(true) : onSave("approvals.pays", "false"))}
          />
        </SettingsRow>
        {ready &&
          limits.map((l) => <ValueRow key={`${l.k}:${value(l.k)}`} {...l} saved={value(l.k)} onSave={onSave} />)}
        <SettingsRow label={t("approvals.block.label")} description={t("approvals.block.description")}>
          <Switch
            aria-label={t("approvals.block.label")}
            disabled={!ready}
            checked={value("agent.blockRisky") === "true"}
            onCheckedChange={(on) => onSave("agent.blockRisky", String(on))}
          />
        </SettingsRow>
        <SettingsRow label={t("approvals.expire.label")} description={t("approvals.expire.description")}>
          <span className="text-sm tabular-nums">
            {t("approvals.expire.value", { minutes: status?.approvalMinutes ?? 0 })}
          </span>
        </SettingsRow>
      </SettingsGroup>
      <AlertDialog open={warn} onOpenChange={setWarn}>
        <AlertDialogContent
          {...kitProps.alertDialogContent}
          title={t("approvals.pays.confirm.title")}
          description={t("approvals.pays.confirm.description")}
          confirmLabel={t("approvals.pays.confirm.submit")}
          onConfirm={() => onSave("approvals.pays", "true")}
        >
          <Callout tone="warn" icon={<Hand />}>
            {t("approvals.auto.warning")}
          </Callout>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}

export function SendLimitRows({
  settings,
  usage,
  onSave,
}: {
  settings: ReadonlyMap<string, Setting>
  usage: SendUsage | undefined
  onSave: Save
}) {
  return (
    <SettingsGroup title={t("approvals.send.title")}>
      <SettingsNote>{t("approvals.send.description")}</SettingsNote>
      {CHANNELS.flatMap((channel) =>
        PERIODS.map((period) => {
          const k = limitKey(channel, period)
          const saved = settings.get(k)?.value
          if (saved === undefined) return null
          return (
            <ValueRow
              key={`${k}:${saved}`}
              k={k}
              saved={saved}
              label={t(`approvals.send.${channel}.${period}`)}
              description={usedText(usage?.[channel][period], period)}
              parse={parseSendLimit}
              numeric
              placeholder={t("approvals.send.none")}
              onSave={onSave}
            />
          )
        }),
      )}
      <SettingsNote icon={<TriangleAlert />}>{t("approvals.send.warning")}</SettingsNote>
    </SettingsGroup>
  )
}

/** What goes ahead without the owner. Only their own session can change it, and for payments only a recent one. */
export function Approvals({
  settings,
  status,
  onSaved,
}: {
  settings: ReadonlyMap<string, Setting>
  status: AgentStatus | undefined
  onSaved: () => void
}) {
  const [error, setError] = useState<string>()
  const [again, setAgain] = useState<null | (() => void)>(null)
  const usage = useQuery("send-limits", () => sendLimits(), 30_000)
  const save: Save = (key, value) => {
    setError(undefined)
    settingsPut({ key }, { value })
      .then(() => {
        usage.reload()
        onSaved()
      })
      .catch((err: unknown) => {
        if (needsReauth(err)) setAgain(() => () => save(key, value))
        else setError(errText(err))
      })
  }
  return (
    <>
      <ApprovalRows settings={settings} status={status} error={error} onSave={save} />
      <SendLimitRows settings={settings} usage={usage.data} onSave={save} />
      <Reauth open={again !== null} onOpenChange={(open) => !open && setAgain(null)} onDone={() => again?.()} />
    </>
  )
}
