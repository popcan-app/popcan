import {
  Button,
  Callout,
  CopyField,
  Dialog,
  DialogContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  Empty,
  Field,
  IconTile,
  Input,
  LineCard,
  LoadError,
  MoreMenu,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SettingsGroup,
  SettingsRow,
  SettingsSelect,
  StatusDot,
  Switch,
  Tag,
} from "@popcan/ui"
import { Cloud, Phone, Plug, TriangleExclamationPoint } from "lucide-react"
import { useEffect, useState } from "react"
import {
  callsRoutesSet,
  callsTrunksCreate,
  callsTrunksDelete,
  callsTrunksUpdate,
  callsOverview,
  settingsList,
  settingsPut,
  numbersAccountsCreate,
  numbersAccountsDelete,
  numbersAccountsRefresh,
  numbersAccountsUpdate,
  numbersLinesRelease,
  numbersLinesUpdate,
  numbersOverview,
  numbersUsage,
  type CallsOverview,
  type NumbersAccount,
  type NumbersLine,
  type NumbersOverview,
  type NumbersUsage,
  type Setting,
  type SipTrunk,
} from "../../api/api.gen"
import { locale, type MessageKey, t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { copy, errorText } from "../../lib/act"
import { when } from "../../lib/format"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { PageShell } from "../../shell/page-shell"
import type { SoundCheck } from "../../lib/phone"
import { usePhone } from "../../shell/phone"
import { TrunkCertificate } from "./call-certificate"
import { RecordingSettings } from "./call-recording"
import { CallsToText } from "../calls/call-transcript"
import {
  addressProblem,
  emptyTrunk,
  extensionForm,
  namedForm,
  newLine,
  portProblem,
  routeSummary,
  transports,
  trunkForm,
  trunkInput,
  trunkProblem,
  voiceLines,
  withTransport,
  type TrunkForm,
} from "../calls/calls-model"
import {
  centsFromInput,
  messagesFromInput,
  centsToInput,
  connectInput,
  connectProblem,
  emptyConnect,
  fieldsOf,
  formatMoney,
  isProviderAccount,
  hookBase,
  hookURL,
  labelProblem,
  lineUsage,
  monthSpend,
  limitChanges,
  priceUnknownNames,
  providers,
  releaseMatches,
  type ConnectForm,
  type Provider,
  type ProviderAccount,
} from "./numbers-model"
import { PolicyLink } from "../settings/send-limits"

import { callsTabs } from "../calls/tabs"

const warnIcon = <TriangleExclamationPoint />
const phoneIcon = <Phone />
const cloudIcon = <Cloud />
const plugIcon = <Plug />
const emptyCalls: CallsOverview = {
  trunks: [],
  routes: [],
  missed: 0,
  unheard: 0,
  toText: false,
}

function providerName(p: NumbersAccount["provider"]): string {
  return p === "sip" ? t("inbox.calls.services.sip.name") : t(`numbersp.provider.${p}`)
}

function useSettings() {
  const q = useQuery("numbers:settings", () => settingsList())
  const value = (key: string) => q.data?.find((s: Setting) => s.key === key)?.value
  const put = (key: string, v: string) => settingsPut({ key }, { value: v }).then(q.reload)
  return { value, put, reload: q.reload }
}

/** What happens in every call, whichever number it is on. */
function CallSettings() {
  const settings = useSettings()
  const [error, setError] = useState<string>()
  const put = (key: string, v: string) => {
    setError(undefined)
    settings.put(key, v).catch((e: unknown) => setError(errorText(e)))
  }
  const on = (key: string) => settings.value(key) === "true"
  return (
    <>
      {error && <Callout tone="danger" icon={warnIcon} title={error} />}
      <SettingsGroup title={t("inbox.calls.settings.title")}>
        <RecordingSettings value={settings.value} put={put} />
        <CallsToText mode={settings.value("calls.transcribe")} onChange={(v) => put("calls.transcribe", v)} />
        <SettingsRow
          label={t("inbox.calls.settings.captions.label")}
          description={t("inbox.calls.settings.captions.description")}
        >
          <Switch
            aria-label={t("inbox.calls.settings.captions.label")}
            checked={on("calls.captions")}
            onCheckedChange={(v) => put("calls.captions", String(v))}
          />
        </SettingsRow>
        <SettingsRow label={t("inbox.calls.settings.spam")} description={t("numbersp.spam.description")}>
          <Switch
            aria-label={t("inbox.calls.settings.spam")}
            checked={on("numbers.blockSpam")}
            onCheckedChange={(v) => put("numbers.blockSpam", String(v))}
          />
        </SettingsRow>
      </SettingsGroup>
    </>
  )
}

function AccountEditor({
  account,
  provider,
  onClose,
  onSaved,
}: {
  account: ProviderAccount | null
  provider: Provider
  onClose: () => void
  onSaved: () => void
}) {
  const [f, setF] = useState<ConnectForm>(() =>
    account
      ? {
          provider: account.provider,
          name: account.name,
          account: account.account ?? "",
          secret: "",
          publicKey: account.publicKey ?? "",
          signatureSecret: "",
        }
      : emptyConnect(provider, t(`numbersp.provider.${provider}`)),
  )
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const need = fieldsOf(f.provider)
  const accountKey = accountKeys[f.provider]
  const set = (k: keyof ConnectForm) => (e: { target: { value: string } }) =>
    setF((x) => ({ ...x, [k]: e.target.value }))
  const submit = () => {
    const problem = connectProblem(f, account !== null)
    if (problem) {
      setError(t(`numbersp.account.problem.${problem}`))
      return
    }
    setBusy(true)
    setError(undefined)
    const body = connectInput(f)
    ;(account ? numbersAccountsUpdate({ id: account.id }, body) : numbersAccountsCreate(body))
      .then(() => {
        onSaved()
        onClose()
      })
      .catch((e: unknown) => setError(errorText(e)))
      .finally(() => setBusy(false))
  }
  const serviceName = t(`numbersp.provider.${f.provider}`)
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={
          account
            ? t("numbersp.account.edit.title", { name: account.name })
            : t("numbersp.account.connect.title", { provider: serviceName })
        }
      >
        <form
          className="grid gap-3"
          autoComplete="off"
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          <Field label={t("numbersp.account.field.name")}>
            <Input maxLength={100} value={f.name} onChange={set("name")} />
          </Field>
          {need.account && accountKey && (
            <Field label={t(accountKey)}>
              <Input maxLength={200} dir="ltr" className="font-mono" value={f.account} onChange={set("account")} />
            </Field>
          )}
          <Field
            label={t(`numbersp.account.field.secret.${f.provider}`)}
            description={account?.hasSecret ? t("numbersp.account.field.secret.keep") : undefined}
          >
            <Input
              type="password"
              maxLength={1000}
              autoComplete="new-password"
              value={f.secret}
              onChange={set("secret")}
            />
          </Field>
          {need.publicKey && (
            <Field label={t("numbersp.account.field.publicKey")}>
              <Input maxLength={64} dir="ltr" className="font-mono" value={f.publicKey} onChange={set("publicKey")} />
            </Field>
          )}
          {need.signatureSecret && (
            <Field
              label={t("numbersp.account.field.signatureSecret.label")}
              description={
                account?.hasSecret
                  ? t("numbersp.account.field.secret.keep")
                  : t("numbersp.account.field.signatureSecret.hint")
              }
            >
              <Input
                type="password"
                maxLength={200}
                autoComplete="new-password"
                value={f.signatureSecret}
                onChange={set("signatureSecret")}
              />
            </Field>
          )}
          {!account && <p className="text-xs text-muted-foreground">{t("callsp.trunk.sites")}</p>}
          {error && <Callout tone="danger" icon={warnIcon} title={error} />}
          <div className="flex justify-end gap-2">
            <Button type="button" onClick={onClose}>
              {t("common.action.cancel")}
            </Button>
            <Button type="submit" variant="primary" disabled={busy}>
              {t("common.action.save")}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}

const accountKeys: Partial<Record<Provider, MessageKey>> = {
  plivo: "numbersp.account.field.account.plivo",
  twilio: "numbersp.account.field.account.twilio",
  vonage: "numbersp.account.field.account.vonage",
  zadarma: "numbersp.account.field.account.zadarma",
}

const serviceDetail: Record<Provider, MessageKey> = {
  zadarma: "numbersp.service.zadarma",
  twilio: "inbox.calls.services.twilio",
  telnyx: "inbox.calls.services.telnyx",
  vonage: "inbox.calls.services.vonage",
  plivo: "numbersp.service.plivo",
}

function ReleaseDialog({
  line,
  account,
  onClose,
  onReleased,
}: {
  line: NumbersLine
  account: NumbersAccount | undefined
  onClose: () => void
  onReleased: () => void
}) {
  const [typed, setTyped] = useState("")
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const provider = providerName(line.provider)
  const matches = releaseMatches(typed, line.number)
  const submit = () => {
    if (!matches) {
      setError(t("numbersp.release.mismatch"))
      return
    }
    setBusy(true)
    setError(undefined)
    numbersLinesRelease({ id: line.id }, { confirm: typed.trim() })
      .then(() => {
        onReleased()
        onClose()
      })
      .catch((e: unknown) => setError(errorText(e)))
      .finally(() => setBusy(false))
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent {...kitProps.dialogContent} title={t("numbersp.release.title", { number: line.number })}>
        <form
          className="grid gap-3"
          autoComplete="off"
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          <Callout tone="danger" icon={warnIcon} title={line.label || line.number}>
            {account?.releases
              ? t("numbersp.release.provider", { provider })
              : t("numbersp.release.unlink", { provider })}
          </Callout>
          <Field label={t("numbersp.release.confirm")} error={error}>
            <Input
              dir="ltr"
              className="font-mono"
              maxLength={64}
              placeholder={line.number}
              value={typed}
              onChange={(e) => setTyped(e.target.value)}
            />
          </Field>
          <div className="flex justify-end gap-2">
            <Button type="button" onClick={onClose}>
              {t("common.action.cancel")}
            </Button>
            <Button type="submit" variant="danger" disabled={busy || !matches}>
              {t("numbersp.release.action")}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function UsageDialog({
  line,
  account,
  usage,
  onClose,
}: {
  line: NumbersLine
  account: NumbersAccount | undefined
  usage: NumbersUsage | undefined
  onClose: () => void
}) {
  const now = useNow(60_000)
  const lu = lineUsage(usage, line.id, locale)
  const au = usage?.accounts.find((a) => a.account === line.account)
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("numbersp.usage.title", { label: line.label || line.number })}
      >
        <SettingsGroup>
          <SettingsRow label={t("numbersp.usage.sent")}>
            <b className="text-sm tabular-nums">{lu.sent}</b>
          </SettingsRow>
          <SettingsRow label={t("numbersp.usage.cost")}>
            <span className="text-sm tabular-nums">{lu.cost ?? t("numbersp.spending.unknown")}</span>
          </SettingsRow>
          <SettingsRow
            label={t("numbersp.usage.balance")}
            description={
              au?.hasBalance
                ? `${account?.name ?? ""} · ${t("numbersp.account.checked", { when: when(au.checkedAt, now) })}`
                : account?.name
            }
          >
            <span className="text-sm tabular-nums">
              {au?.hasBalance ? formatMoney(au.balance, locale) : t("numbersp.spending.unknown")}
            </span>
          </SettingsRow>
          <SettingsRow label={t("numbersp.usage.monthSpend")}>
            <span className="text-sm tabular-nums">
              {au?.hasSpend ? formatMoney(au.monthSpend, locale) : t("numbersp.spending.unknown")}
            </span>
          </SettingsRow>
        </SettingsGroup>
      </DialogContent>
    </Dialog>
  )
}

const routingId = "numbers-line-routing"

function LineSettingsPanel({
  lines,
  picked,
  onPick,
  calls,
  onChanged,
}: {
  lines: readonly NumbersLine[]
  picked: string
  onPick: (id: string) => void
  calls: CallsOverview
  onChanged: () => void
}) {
  const [label, setLabel] = useState<{ id: string; value: string }>()
  const [route, setRoute] = useState<{ id: string; voicemail: boolean }>()
  const [error, setError] = useState<string>()
  const line = lines.find((l) => l.id === picked) ?? lines[0]
  if (!line) return null
  const stored = calls.routes.find((r) => r.line === line.id)
  const draftLabel = label?.id === line.id ? label.value : line.label
  const problem = labelProblem(draftLabel)
  const voicemail = route?.id === line.id ? route.voicemail : (stored?.voicemail ?? true)
  const voiceAvailable = stored?.voice ?? false
  const smsAvailable = line.caps.includes("sms")
  const labels = kitProps.lineSettings.labels
  const save = (patch: { label?: string; sms?: boolean }) => {
    setError(undefined)
    numbersLinesUpdate(
      { id: line.id },
      {
        label: (patch.label ?? line.label).trim(),
        accent: line.accent,
        enabled: line.enabled,
        sms: patch.sms ?? line.sms,
      },
    )
      .then(() => {
        setLabel(undefined)
        onChanged()
      })
      .catch((e: unknown) => setError(errorText(e)))
  }
  const saveVoicemail = (on: boolean) => {
    setError(undefined)
    setRoute({ id: line.id, voicemail: on })
    callsRoutesSet({ id: line.id }, { voicemail: on })
      .then(onChanged)
      .catch((e: unknown) => {
        setRoute(undefined)
        setError(errorText(e))
      })
  }
  return (
    <SettingsGroup
      id={routingId}
      title={t("inbox.calls.lineSettings.title", { label: line.label || line.number })}
      action={
        lines.length > 1 && (
          <SettingsSelect
            label={t("numbersp.lineSettings.pick")}
            value={line.id}
            options={lines.map((l) => ({ value: l.id, label: `${l.label || l.number} · ${l.number}` }))}
            onValueChange={(id) => {
              onPick(id)
              setError(undefined)
            }}
          />
        )
      }
    >
      <SettingsRow label={labels.number}>
        <span dir="ltr" className="min-w-0 truncate font-mono text-sm tabular-nums" title={line.number}>
          {line.number}
        </span>
      </SettingsRow>
      <SettingsRow label={labels.label} description={problem && t(`inbox.calls.lineSettings.${problem}`)}>
        <Input
          aria-label={labels.label}
          aria-invalid={problem ? true : undefined}
          dir="auto"
          maxLength={60}
          className="w-52 max-w-full"
          value={draftLabel}
          onChange={(e) => setLabel({ id: line.id, value: e.target.value })}
        />
      </SettingsRow>
      <SettingsRow
        label={labels.voicemail}
        description={voiceAvailable ? t("callsp.voicemail.description") : t("callsp.line.noVoice")}
      >
        <Switch
          aria-label={labels.voicemail}
          checked={voicemail && voiceAvailable}
          disabled={!voiceAvailable}
          onCheckedChange={saveVoicemail}
        />
      </SettingsRow>
      <SettingsRow label={labels.sms} description={smsAvailable ? labels.smsDescription : labels.noSms}>
        <Switch
          aria-label={labels.sms}
          checked={line.sms && smsAvailable}
          disabled={!smsAvailable}
          onCheckedChange={(sms) => save({ sms })}
        />
      </SettingsRow>
      {(draftLabel !== line.label || error) && (
        <SettingsRow label={error ?? line.number}>
          <Button
            size="sm"
            variant="primary"
            disabled={Boolean(problem) || draftLabel === line.label}
            onClick={() => save({ label: draftLabel })}
          >
            {t("numbersp.lineSettings.save")}
          </Button>
        </SettingsRow>
      )}
    </SettingsGroup>
  )
}

const noLine = "none"

function AgentsGroup({ overview }: { overview: NumbersOverview }) {
  const settings = useSettings()
  const [error, setError] = useState<string>()
  const put = (key: string, v: string) => {
    setError(undefined)
    settings.put(key, v).catch((e: unknown) => setError(errorText(e)))
  }
  return (
    <SettingsGroup title={t("inbox.calls.agents.title")}>
      {error && <Callout tone="danger" icon={warnIcon} title={error} />}
      <PolicyLink />
      <SettingsRow
        label={t("inbox.calls.agents.signUp.label")}
        description={t("inbox.calls.agents.signUp.description")}
      >
        <SettingsSelect
          label={t("inbox.calls.agents.signUp.aria")}
          value={overview.signupLine ?? noLine}
          options={[
            { value: noLine, label: t("numbersp.agents.signUp.none") },
            ...overview.lines
              .filter((l) => l.caps.includes("sms"))
              .map((l) => ({ value: l.id, label: `${l.number} · ${l.label || l.number}` })),
          ]}
          onValueChange={(v) => put("numbers.signupLine", v === noLine ? "" : v)}
        />
      </SettingsRow>
    </SettingsGroup>
  )
}

function SpendingGroup({
  usage,
  accounts,
  onChanged,
}: {
  usage: NumbersUsage | undefined
  accounts: readonly NumbersAccount[]
  onChanged: () => void
}) {
  const settings = useSettings()
  const [cents, setCents] = useState<string>()
  const [msgs, setMsgs] = useState<string>()
  const [error, setError] = useState<string>()
  const stored = usage?.stopAtCents ?? 0
  const storedMsgs = usage?.stopAtMessages ?? 0
  const centsDraft = cents ?? centsToInput(stored)
  const msgsDraft = msgs ?? (storedMsgs > 0 ? String(storedMsgs) : "")
  const parsedCents = centsFromInput(centsDraft)
  const parsedMsgs = messagesFromInput(msgsDraft)
  const changes = limitChanges(usage, cents, msgs)
  const save = () => {
    if (!changes) {
      setError(t("numbersp.spending.limit.invalid"))
      return
    }
    setError(undefined)
    Promise.all(changes.map(([key, value]) => settings.put(key, value)))
      .then(() => {
        setCents(undefined)
        setMsgs(undefined)
        onChanged()
      })
      .catch((e: unknown) => setError(errorText(e)))
  }
  const spend = usage ? monthSpend(usage, locale) : undefined
  const unpriced = priceUnknownNames(usage, accounts)
  return (
    <SettingsGroup title={t("inbox.calls.spending.title")}>
      {unpriced.length > 0 && (
        <SettingsRow
          label={t("numbersp.spending.priceUnknown.label")}
          description={t("numbersp.spending.priceUnknown.description", {
            services: unpriced.join(", "),
            count: unpriced.length,
          })}
        >
          <Tag tone="warn">{t("numbersp.spending.priceUnknown.tag")}</Tag>
        </SettingsRow>
      )}
      <SettingsRow
        label={t("inbox.calls.spending.month.label")}
        description={
          usage ? t("numbersp.spending.recorded", { count: usage.sent }) : t("inbox.calls.spending.month.description")
        }
      >
        {usage?.paused && <Tag tone="warn">{t("numbersp.spending.paused")}</Tag>}
        <b className="text-sm tabular-nums">{spend ?? t("numbersp.spending.unknown")}</b>
      </SettingsRow>
      <SettingsRow
        label={t("inbox.calls.spending.limit.label")}
        description={error ?? t("inbox.calls.spending.limit.description")}
      >
        <Input
          aria-label={t("inbox.calls.spending.limit.label")}
          aria-invalid={parsedCents === undefined || undefined}
          inputMode="decimal"
          dir="ltr"
          className="w-28 tabular-nums"
          maxLength={10}
          placeholder={t("numbersp.spending.limit.none")}
          disabled={!usage}
          value={centsDraft}
          onChange={(e) => setCents(e.target.value)}
        />
      </SettingsRow>
      <SettingsRow
        label={t("numbersp.spending.messages.label")}
        description={t("numbersp.spending.messages.description")}
      >
        <Input
          aria-label={t("numbersp.spending.messages.label")}
          aria-invalid={parsedMsgs === undefined || undefined}
          inputMode="numeric"
          dir="ltr"
          className="w-28 tabular-nums"
          maxLength={7}
          placeholder={t("numbersp.spending.limit.none")}
          disabled={!usage}
          value={msgsDraft}
          onChange={(e) => setMsgs(e.target.value)}
        />
        <Button size="sm" variant="primary" disabled={!usage || changes?.length === 0} onClick={save}>
          {t("numbersp.spending.limit.save")}
        </Button>
      </SettingsRow>
    </SettingsGroup>
  )
}

function TrunkEditor({
  trunk,
  beside,
  lines,
  voice,
  onClose,
  onSaved,
}: {
  trunk: SipTrunk | null
  beside: SipTrunk | undefined
  lines: readonly NumbersLine[]
  voice: readonly string[]
  onClose: () => void
  onSaved: () => void
}) {
  const [f, setF] = useState<TrunkForm>(() =>
    trunk ? trunkForm(trunk) : beside ? extensionForm(beside) : emptyTrunk(t("inbox.calls.services.sip.name")),
  )
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const editing = trunk !== null
  const attachable = lines.filter((l) => l.provider !== "sip" && !voice.includes(l.id))
  const set = (k: keyof TrunkForm) => (e: { target: { value: string } }) => setF((x) => ({ ...x, [k]: e.target.value }))
  const submit = () => {
    const form = beside ? namedForm(f) : f
    const problem = trunkProblem(form, editing)
    if (problem) {
      setError(t(`callsp.trunk.problem.${problem}`))
      return
    }
    setBusy(true)
    setError(undefined)
    const body = trunkInput(form, editing)
    ;(trunk ? callsTrunksUpdate({ id: trunk.id }, body) : callsTrunksCreate(body))
      .then(() => {
        onSaved()
        onClose()
      })
      .catch((e: unknown) => setError(errorText(e)))
      .finally(() => setBusy(false))
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={
          trunk
            ? t("numbersp.account.edit.title", { name: trunk.name })
            : beside
              ? t("callsp.trunk.extension.title", { server: beside.host })
              : t("callsp.trunk.title")
        }
      >
        <form
          className="grid gap-3"
          autoComplete="off"
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          {!beside && (
            <>
              <Field label={t("numbersp.account.field.name")}>
                <Input maxLength={100} dir="auto" value={f.name} onChange={set("name")} />
              </Field>
              <div className="grid min-w-0 grid-cols-2 gap-2 *:first:max-sm:col-span-2 sm:grid-cols-[minmax(0,1fr)_6rem_7rem]">
                <Field label={t("callsp.trunk.field.host")}>
                  <Input maxLength={253} dir="ltr" className="font-mono" value={f.host} onChange={set("host")} />
                </Field>
                <Field label={t("callsp.trunk.field.port")}>
                  <Input
                    inputMode="numeric"
                    maxLength={5}
                    dir="ltr"
                    className="tabular-nums"
                    placeholder={t("callsp.trunk.field.portAuto")}
                    value={f.port}
                    onChange={set("port")}
                  />
                </Field>
                <Field label={t("callsp.trunk.field.transport")}>
                  <Select
                    value={f.transport}
                    onValueChange={(v) => setF((x) => withTransport(x, v as TrunkForm["transport"]))}
                  >
                    <SelectTrigger aria-label={t("callsp.trunk.field.transport")} />
                    <SelectContent>
                      {transports.map((tr) => (
                        <SelectItem key={tr} value={tr}>
                          {tr.toUpperCase()}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </Field>
              </div>
              {f.transport === "tls" ? (
                <SettingsRow label={t("callsp.trunk.field.srtp")} description={t("callsp.trunk.field.srtpHint")}>
                  <Switch
                    aria-label={t("callsp.trunk.field.srtp")}
                    checked={f.srtp}
                    onCheckedChange={(srtp) => setF((x) => ({ ...x, srtp }))}
                  />
                </SettingsRow>
              ) : (
                <p className="text-xs text-muted-foreground">{t("callsp.trunk.field.transportPlain")}</p>
              )}
              <Field label={t("callsp.trunk.field.domain")} description={t("callsp.trunk.field.domainHint")}>
                <Input maxLength={253} dir="ltr" className="font-mono" value={f.domain} onChange={set("domain")} />
              </Field>
            </>
          )}
          <Field label={t("callsp.trunk.field.username")}>
            <Input maxLength={128} dir="ltr" className="font-mono" value={f.username} onChange={set("username")} />
          </Field>
          {!beside && (
            <Field label={t("callsp.trunk.field.authUser")} description={t("callsp.trunk.field.authUserHint")}>
              <Input maxLength={128} dir="ltr" className="font-mono" value={f.authUser} onChange={set("authUser")} />
            </Field>
          )}
          <Field
            label={t("callsp.trunk.field.password")}
            description={trunk?.hasPassword ? t("numbersp.account.field.secret.keep") : undefined}
          >
            <Input
              type="password"
              maxLength={256}
              autoComplete="new-password"
              value={f.password}
              onChange={set("password")}
            />
          </Field>
          {!editing && !beside && (
            <Field label={t("callsp.trunk.field.line")} description={t("callsp.trunk.field.lineHint")}>
              <Select value={f.line} onValueChange={(line) => setF((x) => ({ ...x, line }))}>
                <SelectTrigger aria-label={t("callsp.trunk.field.line")} />
                <SelectContent>
                  <SelectItem value={newLine}>{t("callsp.trunk.field.lineNew")}</SelectItem>
                  {attachable.map((l) => (
                    <SelectItem key={l.id} value={l.id}>
                      {l.label || l.number} · {l.number}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
          )}
          {!editing && !beside && f.line === newLine && (
            <Field label={t("callsp.trunk.field.number")} description={t("callsp.trunk.field.numberHint")}>
              <Input
                type="tel"
                maxLength={32}
                dir="ltr"
                className="font-mono tabular-nums"
                value={f.number}
                onChange={set("number")}
              />
            </Field>
          )}
          {!editing && <p className="text-xs text-muted-foreground">{t("callsp.trunk.sites")}</p>}
          {error && <Callout tone="danger" icon={warnIcon} title={error} />}
          <div className="flex justify-end gap-2">
            <Button type="button" onClick={onClose}>
              {t("common.action.cancel")}
            </Button>
            <Button type="submit" variant="primary" disabled={busy}>
              {t("common.action.save")}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function trunkState(tr: SipTrunk | undefined): { text: string; tone: "ok" | "warn" | "danger" | undefined } {
  if (!tr) return { text: t("callsp.trunk.state.off"), tone: undefined }
  switch (tr.state) {
    case "registered":
      return { text: t("callsp.trunk.state.registered"), tone: "ok" }
    case "registering":
      return { text: t("callsp.trunk.state.registering"), tone: "warn" }
    case "failed":
      return { text: t("callsp.trunk.state.failed"), tone: "danger" }
  }
  return { text: t("callsp.trunk.state.off"), tone: undefined }
}

function SipAccountCard({
  account,
  trunk,
  now,
  onEdit,
  onAdd,
  onRemove,
  onChanged,
}: {
  account: NumbersAccount
  trunk: SipTrunk | undefined
  now: number
  onChanged: () => void
  onEdit: () => void
  onAdd: () => void
  onRemove: () => void
}) {
  const st = trunkState(trunk)
  return (
    <div className="grid min-w-0 gap-2 rounded-lg border border-border bg-surface p-3">
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <IconTile icon={plugIcon} tone={st.tone === "danger" ? "warn" : "ok"} />
        <span className="grid min-w-0 flex-1 leading-snug">
          <span dir="auto" className="min-w-0 truncate text-sm font-medium">
            {account.name}
          </span>
          <span className="min-w-0 truncate text-label text-muted-foreground">
            {providerName("sip")}
            {trunk ? ` · ${trunk.username}@${trunk.domain || trunk.host}` : ""}
            {trunk?.registeredAt ? ` · ${t("callsp.trunk.since", { when: when(trunk.registeredAt, now) })}` : ""}
          </span>
        </span>
        <Tag tone={st.tone}>
          <StatusDot status={st.tone === "ok" ? "ok" : st.tone === "danger" ? "error" : "off"} label={null} />
          {st.text}
        </Tag>
        <MoreMenu label={t("common.action.more")}>
          <DropdownMenuItem disabled={!trunk} onSelect={onEdit}>
            {t("numbersp.account.menu.edit")}
          </DropdownMenuItem>
          <DropdownMenuItem disabled={!trunk} onSelect={onAdd}>
            {t("callsp.trunk.addExtension")}
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem tone="danger" onSelect={onRemove}>
            {t("numbersp.account.remove.action")}
          </DropdownMenuItem>
        </MoreMenu>
      </div>
      {trunk?.state === "failed" && (
        <p role="status" className="text-sm text-danger">
          {t(`callsp.trunk.error.${trunk.error ?? "provider"}`)}
        </p>
      )}
      {trunk && <TrunkCertificate trunk={trunk} onChanged={onChanged} />}
    </div>
  )
}

const autoLine = "auto"

function ConnectionGroup({
  calls,
  lines,
  onChanged,
}: {
  calls: CallsOverview
  lines: readonly NumbersLine[]
  onChanged: () => void
}) {
  const settings = useSettings()
  const [error, setError] = useState<string>()
  const [net, setNet] = useState<{ port: string; address: string }>()
  const put = (key: string, v: string) => {
    setError(undefined)
    return settings.put(key, v).catch((e: unknown) => setError(errorText(e)))
  }
  const voice = voiceLines(calls.routes)
  const outgoing = settings.value("calls.outgoingLine") ?? ""
  const stored = {
    port: settings.value("calls.soundPort") ?? "",
    address: settings.value("calls.publicAddress") ?? "",
  }
  const draft = net ?? stored
  const bad = portProblem(draft.port) || addressProblem(draft.address)
  const dirty = net !== undefined && (net.port !== stored.port || net.address !== stored.address)
  const saveNet = () => {
    if (bad) {
      setError(t("callsp.sip.network.invalid"))
      return
    }
    setError(undefined)
    Promise.all([
      settings.put("calls.soundPort", draft.port.trim()),
      settings.put("calls.publicAddress", draft.address.trim()),
    ])
      .then(() => {
        setNet(undefined)
        onChanged()
      })
      .catch((e: unknown) => setError(errorText(e)))
  }
  const edit = (k: "port" | "address") => (e: { target: { value: string } }) =>
    setNet({ ...draft, [k]: e.target.value })
  return (
    <SettingsGroup title={t("inbox.calls.sip.title")}>
      {error && <Callout tone="danger" icon={warnIcon} title={error} />}
      <SettingsRow label={t("callsp.outgoing.label")} description={t("callsp.outgoing.description")}>
        <SettingsSelect
          label={t("callsp.outgoing.label")}
          value={voice.includes(outgoing) ? outgoing : autoLine}
          disabled={voice.length === 0}
          options={[
            { value: autoLine, label: t("callsp.outgoing.auto") },
            ...lines
              .filter((l) => voice.includes(l.id))
              .map((l) => ({ value: l.id, label: `${l.label || l.number} · ${l.number}` })),
          ]}
          onValueChange={(v) => void put("calls.outgoingLine", v === autoLine ? "" : v)}
        />
      </SettingsRow>
      <SettingsRow label={t("callsp.sip.network.sound")} description={t("callsp.sip.network.soundHint")}>
        <Input
          aria-label={t("callsp.sip.network.sound")}
          aria-invalid={portProblem(draft.port) || undefined}
          dir="ltr"
          maxLength={5}
          inputMode="numeric"
          className="w-40 font-mono tabular-nums"
          value={draft.port}
          onChange={edit("port")}
        />
      </SettingsRow>
      <SettingsRow label={t("callsp.sip.network.address")} description={t("callsp.sip.network.addressHint")}>
        <Input
          aria-label={t("callsp.sip.network.address")}
          aria-invalid={addressProblem(draft.address) || undefined}
          dir="ltr"
          maxLength={253}
          className="w-40 font-mono"
          value={draft.address}
          onChange={edit("address")}
        />
        <Button size="sm" variant="primary" disabled={!dirty} onClick={saveNet}>
          {t("common.action.save")}
        </Button>
      </SettingsRow>
      <SoundCheckRow port={stored.port} disabled={dirty} />
    </SettingsGroup>
  )
}

function SoundCheckRow({ port, disabled }: { port: string; disabled: boolean }) {
  const phone = usePhone()
  const [result, setResult] = useState<SoundCheck | "running">()
  const run = () => {
    setResult("running")
    void phone.check().then(setResult)
  }
  return (
    <SettingsRow
      label={t("callsp.sip.check.label")}
      description={
        <span role="status">
          {result === undefined
            ? t("callsp.sip.check.hint")
            : result === "media"
              ? t("callsp.sip.check.media", { port })
              : t(`callsp.sip.check.${result}`)}
        </span>
      }
    >
      {result === "ok" && <StatusDot status="ok" label={null} />}
      <Button size="sm" disabled={disabled || result === "running" || !phone.snapshot.connected} onClick={run}>
        {t("callsp.sip.check.action")}
      </Button>
    </SettingsRow>
  )
}

function callsDetail(l: NumbersLine, calls: CallsOverview): string {
  const route = calls.routes.find((r) => r.line === l.id)
  const summary = routeSummary(route, l.caps.includes("voice"))
  if (summary === "none") return t("numbersp.line.none")
  if (summary === "noAccount") return t("callsp.line.noAccount")
  return summary === "voicemail" ? t("callsp.line.panelVoicemail") : t("callsp.line.panel")
}

function LinesTab({
  overview,
  calls,
  usage,
  onChanged,
}: {
  overview: NumbersOverview
  calls: CallsOverview
  usage: NumbersUsage | undefined
  onChanged: () => void
}) {
  const now = useNow(60_000)
  const [editing, setEditing] = useState<{ account: ProviderAccount | null; provider: Provider }>()
  const [sipEditing, setSipEditing] = useState<{ trunk: SipTrunk | null; beside?: SipTrunk }>()
  const [releasing, setReleasing] = useState<NumbersLine>()
  const [showUsage, setShowUsage] = useState<NumbersLine>()
  const [picked, setPicked] = useState(overview.lines[0]?.id ?? "")
  const [error, setError] = useState<string>()
  const voice = voiceLines(calls.routes)
  const run = (p: Promise<unknown>) => {
    setError(undefined)
    p.then(onChanged).catch((e: unknown) => setError(errorText(e)))
  }
  const accountOf = (id: string) => overview.accounts.find((a) => a.id === id)
  const smsState = (l: NumbersLine) => {
    if (!l.caps.includes("sms")) return t("numbersp.line.none")
    if (!l.sms) return t("numbersp.line.sms.off")
    if (overview.paused) return t("numbersp.line.sms.paused")
    return t("numbersp.line.sms.on")
  }
  const openRouting = (id: string) => {
    setPicked(id)
    document.getElementById(routingId)?.scrollIntoView({ block: "start" })
  }
  const removeSip = (a: NumbersAccount) => {
    if (window.confirm(t("callsp.trunk.removeConfirm", { name: a.name }))) run(callsTrunksDelete({ id: a.id }))
  }
  const base = hookBase(overview.hookOrigin, window.location.origin)
  return (
    <div className="grid max-w-220 min-w-0 content-start gap-5 px-5.5 pt-4 pb-8">
      {error && <Callout tone="danger" icon={warnIcon} title={error} />}
      <section className="grid min-w-0 gap-1.5">
        <h2 className="min-w-0 truncate ps-1 text-label font-semibold text-muted-foreground">
          {t("inbox.calls.lines.title")}
        </h2>
        {overview.lines.length === 0 ? (
          <Empty
            icon={phoneIcon}
            title={t("numbersp.lines.empty.title")}
            description={t("numbersp.lines.empty.description")}
          />
        ) : (
          <div className="grid grid-cols-[repeat(auto-fill,minmax(16rem,1fr))] gap-2.5">
            {overview.lines.map((l) => (
              <LineCard
                {...kitProps.lineCard}
                key={l.id}
                number={l.number}
                label={l.label || l.number}
                provider={accountOf(l.account)?.name ?? providerName(l.provider)}
                kind={l.caps.includes("voice") || voice.includes(l.id) ? "voice" : "sms"}
                accent={l.accent}
                capabilities={l.caps.map((c) =>
                  c === "sms" ? t("inbox.calls.line.capability.sms") : t("inbox.calls.line.capability.voice"),
                )}
                cost={lineUsage(usage, l.id, locale).cost}
                details={[
                  { label: t("inbox.calls.line.calls"), value: callsDetail(l, calls) },
                  { label: t("inbox.calls.line.sms"), value: smsState(l) },
                ]}
                enabled={l.enabled}
                onEnabledChange={(enabled) =>
                  run(numbersLinesUpdate({ id: l.id }, { label: l.label, accent: l.accent, enabled }))
                }
                onRouting={() => openRouting(l.id)}
                onRelease={l.provider === "sip" ? undefined : () => setReleasing(l)}
                menuItems={
                  <DropdownMenuItem onSelect={() => setShowUsage(l)}>{t("inbox.calls.line.usage")}</DropdownMenuItem>
                }
              />
            ))}
          </div>
        )}
      </section>
      <LineSettingsPanel
        lines={overview.lines}
        picked={picked}
        onPick={setPicked}
        calls={calls}
        onChanged={onChanged}
      />
      {overview.accounts.length > 0 && (
        <section className="grid min-w-0 gap-2">
          <h2 className="min-w-0 truncate ps-1 text-label font-semibold text-muted-foreground">
            {t("numbersp.accounts.title")}
          </h2>
          {overview.accounts.map((a) => {
            if (!isProviderAccount(a)) {
              const trunk = calls.trunks.find((tr) => tr.id === a.id)
              return (
                <SipAccountCard
                  key={a.id}
                  account={a}
                  trunk={trunk}
                  now={now}
                  onEdit={() => trunk && setSipEditing({ trunk })}
                  onAdd={() => trunk && setSipEditing({ trunk: null, beside: trunk })}
                  onRemove={() => removeSip(a)}
                  onChanged={onChanged}
                />
              )
            }
            return (
              <div key={a.id} className="grid min-w-0 gap-2 rounded-lg border border-border bg-surface p-3">
                <div className="flex min-w-0 flex-wrap items-center gap-2">
                  <IconTile icon={cloudIcon} tone={a.error ? "warn" : "primary"} />
                  <span className="grid min-w-0 flex-1 leading-snug">
                    <span dir="auto" className="min-w-0 truncate text-sm font-medium">
                      {a.name}
                    </span>
                    <span className="min-w-0 truncate text-label text-muted-foreground">
                      {providerName(a.provider)}
                      {a.checkedAt ? ` · ${t("numbersp.account.checked", { when: when(a.checkedAt, now) })}` : ""}
                    </span>
                  </span>
                  {a.error && (
                    <Tag tone="danger">
                      <TriangleExclamationPoint aria-hidden />
                      {t(`numbersp.account.error.${a.error}`)}
                    </Tag>
                  )}
                  <MoreMenu label={t("common.action.more")}>
                    <DropdownMenuItem onSelect={() => setEditing({ account: a, provider: a.provider })}>
                      {t("numbersp.account.menu.edit")}
                    </DropdownMenuItem>
                    <DropdownMenuItem onSelect={() => run(numbersAccountsRefresh({ id: a.id }))}>
                      {t("numbersp.account.menu.refresh")}
                    </DropdownMenuItem>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem
                      tone="danger"
                      onSelect={() => {
                        if (window.confirm(t("numbersp.account.remove.confirm", { name: a.name })))
                          run(numbersAccountsDelete({ id: a.id }))
                      }}
                    >
                      {t("numbersp.account.remove.action")}
                    </DropdownMenuItem>
                  </MoreMenu>
                </div>
                <CopyField
                  {...kitProps.copyField}
                  label={t("numbersp.account.hook.label")}
                  value={hookURL(base, a.hookPath)}
                  onCopy={(v) => copy(v)}
                />
                <p className="text-xs text-muted-foreground">
                  {t("numbersp.account.hook.description")}
                  {a.signsUrl && !overview.hookOrigin ? ` ${t("numbersp.account.hook.signsUrl")}` : ""}
                  {a.polls ? ` ${t("numbersp.account.hook.polls")}` : ""}
                </p>
              </div>
            )
          })}
        </section>
      )}
      <section className="grid min-w-0 gap-1.5">
        <h2 className="min-w-0 truncate ps-1 text-label font-semibold text-muted-foreground">
          {t("inbox.calls.services.title")}
        </h2>
        <div className="grid grid-cols-[repeat(auto-fill,minmax(13.75rem,1fr))] gap-2.5">
          {providers.map((p) => (
            <Button
              key={p}
              tilt={0.5}
              onClick={() => setEditing({ account: null, provider: p })}
              className="squircle flex min-w-0 justify-start gap-2.5 rounded-xl px-3 py-2.5 text-start whitespace-normal"
            >
              <IconTile icon={cloudIcon} tone="primary" />
              <span className="grid min-w-0 flex-1 leading-snug">
                <span className="min-w-0 truncate text-sm font-medium">{t(`numbersp.provider.${p}`)}</span>
                <span className="min-w-0 truncate text-label font-normal text-muted-foreground">
                  {t(serviceDetail[p])}
                </span>
              </span>
            </Button>
          ))}
          <Button
            tilt={0.5}
            onClick={() => setSipEditing({ trunk: null })}
            className="squircle flex min-w-0 justify-start gap-2.5 rounded-xl px-3 py-2.5 text-start whitespace-normal"
          >
            <IconTile icon={plugIcon} tone="ok" />
            <span className="grid min-w-0 flex-1 leading-snug">
              <span className="min-w-0 truncate text-sm font-medium">{t("inbox.calls.services.sip.name")}</span>
              <span
                className="min-w-0 truncate text-label font-normal text-muted-foreground"
                title={t("inbox.calls.services.sip.description")}
              >
                {t("inbox.calls.services.sip.description")}
              </span>
            </span>
          </Button>
        </div>
      </section>
      <ConnectionGroup calls={calls} lines={overview.lines} onChanged={onChanged} />
      <CallSettings />
      <AgentsGroup overview={overview} />
      <SpendingGroup usage={usage} accounts={overview.accounts} onChanged={onChanged} />
      {editing && (
        <AccountEditor
          key={editing.account?.id ?? editing.provider}
          account={editing.account}
          provider={editing.provider}
          onClose={() => setEditing(undefined)}
          onSaved={onChanged}
        />
      )}
      {sipEditing && (
        <TrunkEditor
          key={sipEditing.trunk?.id ?? sipEditing.beside?.id ?? "new"}
          trunk={sipEditing.trunk}
          beside={sipEditing.beside}
          lines={overview.lines}
          voice={voice}
          onClose={() => setSipEditing(undefined)}
          onSaved={onChanged}
        />
      )}
      {releasing && (
        <ReleaseDialog
          line={releasing}
          account={accountOf(releasing.account)}
          onClose={() => setReleasing(undefined)}
          onReleased={onChanged}
        />
      )}
      {showUsage && (
        <UsageDialog
          line={showUsage}
          account={accountOf(showUsage.account)}
          usage={usage}
          onClose={() => setShowUsage(undefined)}
        />
      )}
    </div>
  )
}

function status(data: NumbersOverview | undefined, usage: NumbersUsage | undefined): string {
  const lines = data?.lines.filter((l) => l.enabled).length ?? 0
  const conversations = data?.threads ?? 0
  const spend = usage ? monthSpend(usage, locale) : undefined
  if (spend) return t("numbersp.statusSpend", { lines, conversations, spend })
  return t("numbersp.status", { lines, conversations, unread: data?.unread ?? 0 })
}

export default function Numbers() {
  const ov = useQuery("numbers:overview", () => numbersOverview(), 60_000)
  const usage = useQuery("numbers:usage", () => numbersUsage(), 120_000)
  const cq = useQuery("calls:overview", () => callsOverview(), 30_000)
  const reloadCalls = cq.reload
  useEffect(() => {
    if (!cq.data?.trunks.some((tr) => tr.state === "registering")) return undefined
    const timer = setTimeout(reloadCalls, 2000)
    return () => clearTimeout(timer)
  }, [cq.data, reloadCalls])
  const reload = () => {
    ov.reload()
    usage.reload()
    cq.reload()
  }
  const data = ov.data
  return (
    <PageShell section="calls" pageKey="numbers" tabs={callsTabs("numbers")} status={status(data, usage.data)}>
      {ov.error && !data ? <LoadError {...kitProps.loadError} onRetry={ov.reload} /> : null}
      {data ? <LinesTab overview={data} calls={cq.data ?? emptyCalls} usage={usage.data} onChanged={reload} /> : null}
    </PageShell>
  )
}
