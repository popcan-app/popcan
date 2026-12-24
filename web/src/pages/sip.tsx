import {
  Button,
  Callout,
  CodeCard,
  CopyField,
  Dialog,
  DialogContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  Empty,
  Field,
  IconButton,
  IconTile,
  Input,
  LineCard,
  LineSettings,
  LineTag,
  LoadError,
  MessageThread,
  MoreMenu,
  ReplyComposer,
  SegmentedControl,
  SegmentedControlItem,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SettingsGroup,
  SettingsRow,
  SettingsSelect,
  SmsThreadList,
  StatusDot,
  Switch,
  Tag,
  Textarea,
  type LineSettingsValue,
  type SmsThreadSummary,
  type ThreadMessage,
} from "@popcan/ui"
import { Ban, Cloud, KeyRound, MessageSquare, Phone, Plug, Plus, TriangleExclamationPoint } from "lucide-react"
import { useEffect, useEffectEvent, useMemo, useRef, useState, type ReactNode } from "react"
import {
  callsRoutesSet,
  callsTrunksCreate,
  callsTrunksDelete,
  callsTrunksUpdate,
  callsUsersCreate,
  callsUsersDelete,
  callsOverview,
  contactsCreate,
  settingsList,
  settingsPut,
  numbersAccountsCreate,
  numbersAccountsDelete,
  numbersAccountsRefresh,
  numbersAccountsUpdate,
  numbersBlock,
  numbersDraft,
  numbersLinesRelease,
  numbersLinesUpdate,
  numbersOverview,
  numbersSend,
  numbersThreadsGet,
  numbersThreadsList,
  numbersThreadsUpdate,
  numbersUsage,
  type CallsOverview,
  type NewSipUser,
  type NumbersAccount,
  type NumbersLine,
  type NumbersOverview,
  type NumbersUsage,
  type Setting,
  type SipTrunk,
  type SmsThread,
} from "../api/api.gen"
import { locale, type MessageKey, t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { when } from "../lib/format"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import type { SoundCheck } from "../lib/phone"
import { usePhone } from "../shell/phone"
import { CallHistory } from "./call-history"
import { CallsToText } from "./call-transcript"
import {
  addressProblem,
  answerFromSwitch,
  answerOn,
  callable,
  emptyTrunk,
  forwardOptions,
  listenProblem,
  newLine,
  portProblem,
  registered,
  routeSummary,
  textSwitch,
  transports,
  trunkForm,
  trunkInput,
  trunkProblem,
  userProblem,
  voiceLines,
  type AnswerPolicy,
  type ForwardOption,
  type PlacePolicy,
  type TrunkForm,
} from "./calls-model"
import {
  canSms,
  centsFromInput,
  messagesFromInput,
  centsToInput,
  connectInput,
  connectProblem,
  displayName,
  emptyConnect,
  fieldsOf,
  formatMoney,
  isProviderAccount,
  hookBase,
  hookURL,
  labelProblem,
  lineUsage,
  monthSpend,
  normalizePeer,
  policyValue,
  preview,
  limitChanges,
  priceUnknownNames,
  providers,
  readsNow,
  releaseMatches,
  shortLabel,
  shownMessages,
  validPeer,
  type ConnectForm,
  type Provider,
  type ProviderAccount,
  type ReadPolicy,
  type SendPolicy,
} from "./sip-model"
import { LimitsLink } from "./send-limits"

type Tab = "sms" | "calls" | "lines"

const warnIcon = <TriangleExclamationPoint />
const smsIcon = <MessageSquare />
const phoneIcon = <Phone />
const cloudIcon = <Cloud />
const plugIcon = <Plug />
const keyIcon = <KeyRound />
const noVoiceReason = () => t("callsp.noVoice")
const laterReason = () => t("callsp.agents.later")
const emptyCalls: CallsOverview = {
  trunks: [],
  users: [],
  routes: [],
  endpoint: { codecs: [], listen: "", listening: false, secure: false },
  live: [],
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

function errText(e: unknown): string {
  return e instanceof Error && e.message ? e.message : t("numbersp.error")
}

function lineTag(l: NumbersLine | undefined): ReactNode {
  return l ? <LineTag accent={l.accent} label={shortLabel(l)} /> : undefined
}

function badgeOf(th: SmsThread): ReactNode {
  if (!th.lure && !th.hasCode) return undefined
  return (
    <>
      {th.lure && (
        <Tag size="sm" tone="danger">
          {t("inbox.calls.messages.spamLikely")}
        </Tag>
      )}
      {th.hasCode && (
        <Tag size="sm" tone="ok">
          <KeyRound aria-hidden />
          {t("inbox.calls.messages.code")}
        </Tag>
      )}
    </>
  )
}

const THREAD_MS = 10_000

function ThreadView({
  id,
  lines,
  now,
  blocked,
  paused,
  voice,
  onChanged,
}: {
  id: string
  lines: readonly NumbersLine[]
  now: number
  blocked: boolean
  paused: boolean
  voice: readonly string[]
  onChanged: () => void
}) {
  const { dial } = usePhone()
  const q = useQuery(`sms:${id}`, () => numbersThreadsGet({ id }), THREAD_MS)
  const shownThread = q.data
  const seen = useRef<string>(undefined)
  const changed = useEffectEvent(onChanged)
  useEffect(() => {
    if (!shownThread || document.visibilityState !== "visible") return
    const before = seen.current
    const read = readsNow(shownThread, before)
    seen.current = shownMessages(shownThread)
    if (!read) return
    numbersThreadsUpdate({ id }, { unread: false })
      .then(() => changed())
      .catch(() => {
        seen.current = before
      })
  }, [id, shownThread])
  const [draft, setDraft] = useState("")
  const [sending, setSending] = useState(false)
  const [drafting, setDrafting] = useState(false)
  const [error, setError] = useState<string>()
  const th = q.data
  const messages = useMemo<ThreadMessage[]>(
    () =>
      (th?.messages ?? []).map((m) => ({
        id: m.id,
        direction: m.direction,
        text: m.text,
        time: when(m.at, now),
        attachment: m.code ? (
          <CodeCard
            {...kitProps.codeCard}
            code={m.code}
            source={t("inbox.calls.thread.codeSource", { name: th ? displayName(th) : "" })}
            onCopy={() => void navigator.clipboard.writeText(m.code ?? "")}
          />
        ) : undefined,
        note: m.blocked ? (
          <>
            <Ban aria-hidden />
            <span className="min-w-0">{t("numbersp.thread.blockedNote")}</span>
          </>
        ) : m.status ? (
          <>
            <TriangleExclamationPoint aria-hidden />
            <span className="min-w-0">
              {m.status === "partial" ? t("numbersp.thread.partialNote") : t("numbersp.thread.failedNote")}
            </span>
          </>
        ) : undefined,
      })),
    [th, now],
  )
  if (q.error && !th) return <LoadError {...kitProps.loadError} onRetry={q.reload} />
  if (!th) return null
  const line = lines.find((l) => l.id === th.line)
  const sms = line ? canSms(line) && !paused : false
  const name = displayName(th)
  const canCall = voice.includes(th.line) && callable(th.peer)
  const run = (p: Promise<unknown>) => {
    setError(undefined)
    p.then(() => {
      q.reload()
      onChanged()
    }).catch((e: unknown) => setError(errText(e)))
  }
  const send = (text: string) => {
    if (!line || !text.trim()) return
    setSending(true)
    setError(undefined)
    numbersSend({ line: line.id, to: th.peer, text })
      .then(() => {
        setDraft("")
        q.reload()
        onChanged()
      })
      .catch(() => setError(t("numbersp.send.error")))
      .finally(() => setSending(false))
  }
  const block = () => run(numbersBlock({ number: th.peer, blocked: !blocked }))
  const addContact = () => run(contactsCreate({ name: th.peer, phones: [{ value: th.peer }] }))
  const assist = () => {
    setDrafting(true)
    setError(undefined)
    numbersDraft({ id })
      .then((d) => setDraft(d.text))
      .catch((e: unknown) => setError(errText(e)))
      .finally(() => setDrafting(false))
  }
  return (
    <div className="grid h-full min-h-0 grid-rows-[auto_minmax(0,1fr)_auto]">
      <div className="flex min-h-9.5 min-w-0 flex-wrap items-center gap-2 border-b border-border px-3 py-1.5">
        <div className="grid min-w-0 flex-1 leading-snug">
          <span dir="auto" className="min-w-0 truncate text-sm font-medium" title={name}>
            {name}
          </span>
          {th.name && (
            <span
              dir="ltr"
              className="min-w-0 truncate text-start font-mono text-2xs text-muted-foreground tabular-nums"
            >
              {th.peer}
            </span>
          )}
        </div>
        {lineTag(line)}
        <IconButton
          label={t("inbox.calls.thread.call", { name })}
          title={canCall ? undefined : noVoiceReason()}
          disabled={!canCall}
          onClick={() => void dial(th.line, th.peer)}
        >
          <Phone aria-hidden />
        </IconButton>
        <MoreMenu label={t("common.action.more")}>
          {!th.name && <DropdownMenuItem onSelect={addContact}>{t("inbox.calls.thread.addContact")}</DropdownMenuItem>}
          <DropdownMenuItem onSelect={() => run(numbersThreadsUpdate({ id }, { unread: true }))}>
            {t("inbox.calls.thread.markUnread")}
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem tone={blocked ? undefined : "danger"} onSelect={block}>
            {blocked ? t("numbersp.blocked.unblock") : t("inbox.calls.thread.block")}
          </DropdownMenuItem>
        </MoreMenu>
      </div>
      <div className="min-h-0 overflow-y-auto">
        <div className="grid min-h-full min-w-0 content-end gap-1.5 px-4.5 py-4">
          {th.lure && (
            <Callout
              tone="danger"
              icon={warnIcon}
              title={t("inbox.calls.thread.phishing.title")}
              actions={
                !blocked && (
                  <Button size="sm" variant="danger" onClick={block}>
                    {t("inbox.calls.thread.block")}
                  </Button>
                )
              }
            >
              {t("inbox.calls.thread.phishing.detail")}
            </Callout>
          )}
          <MessageThread
            {...kitProps.messageThread}
            label={t("inbox.calls.thread.label", { name })}
            inLabel={t("inbox.calls.thread.they")}
            messages={messages}
          />
        </div>
      </div>
      <ReplyComposer
        {...kitProps.replyComposer}
        variant="inline"
        label={t("inbox.calls.composer.label")}
        value={draft}
        onValueChange={setDraft}
        onSend={send}
        onAssist={sms && !drafting ? assist : undefined}
        sending={sending || drafting}
        error={error}
        placeholder={sms ? t("inbox.calls.composer.placeholder") : t("inbox.calls.composer.noSms")}
        disabled={!sms}
        disabledReason={paused ? t("numbersp.composer.paused") : t("inbox.calls.composer.noSmsReason")}
        from={line ? t("inbox.calls.composer.from", { number: line.number }) : undefined}
        maxLength={1600}
      />
    </div>
  )
}

function NewMessage({
  lines,
  open,
  onOpenChange,
  onSent,
}: {
  lines: readonly NumbersLine[]
  open: boolean
  onOpenChange: (open: boolean) => void
  onSent: (thread: string) => void
}) {
  const usable = lines.filter(canSms)
  const [line, setLine] = useState(usable[0]?.id ?? "")
  const [to, setTo] = useState("")
  const [text, setText] = useState("")
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const submit = () => {
    if (!validPeer(to)) {
      setError(t("numbersp.new.to.invalid"))
      return
    }
    setBusy(true)
    setError(undefined)
    numbersSend({ line, to: normalizePeer(to), text })
      .then((r) => {
        onOpenChange(false)
        if (r.thread) onSent(r.thread.id)
      })
      .catch(() => setError(t("numbersp.send.error")))
      .finally(() => setBusy(false))
  }
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent {...kitProps.dialogContent} title={t("numbersp.new.title")}>
        {usable.length === 0 ? (
          <Callout tone="warn" icon={warnIcon} title={t("inbox.calls.composer.noSmsReason")} />
        ) : (
          <form
            className="grid gap-3"
            onSubmit={(e) => {
              e.preventDefault()
              submit()
            }}
          >
            <Field label={t("numbersp.new.line")}>
              <Select value={line} onValueChange={setLine}>
                <SelectTrigger aria-label={t("numbersp.new.line")} />
                <SelectContent>
                  {usable.map((l) => (
                    <SelectItem key={l.id} value={l.id}>
                      {l.label || l.number} · {l.number}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            <Field label={t("numbersp.new.to.label")}>
              <Input type="tel" dir="ltr" maxLength={32} value={to} onChange={(e) => setTo(e.target.value)} />
            </Field>
            <Field label={t("inbox.calls.composer.label")} error={error}>
              <Textarea rows={4} maxLength={1600} required value={text} onChange={(e) => setText(e.target.value)} />
            </Field>
            <div className="flex justify-end gap-2">
              <Button type="button" onClick={() => onOpenChange(false)}>
                {t("common.action.cancel")}
              </Button>
              <Button type="submit" variant="primary" disabled={busy || !text.trim()}>
                {kitProps.replyComposer.sendLabel}
              </Button>
            </div>
          </form>
        )}
      </DialogContent>
    </Dialog>
  )
}

function MessagesTab({
  overview,
  voice,
  onChanged,
}: {
  overview: NumbersOverview
  voice: readonly string[]
  onChanged: () => void
}) {
  const now = useNow(60_000)
  const [filter, setFilter] = useState("all")
  const [selected, setSelected] = useState<string>()
  const [writing, setWriting] = useState(false)
  const lineParam = filter === "all" ? undefined : filter
  const list = useQuery(`sms:list:${filter}`, () => numbersThreadsList({ line: lineParam }), 30_000)
  const items = list.data?.items ?? []
  const smsLines = overview.lines.filter((l) => l.caps.includes("sms"))
  const refresh = () => {
    list.reload()
    onChanged()
  }
  const summaries: SmsThreadSummary[] = items.map((th) => ({
    id: th.id,
    contact: displayName(th),
    number: th.name ? th.peer : undefined,
    preview: preview(th, (text) => t("inbox.calls.messages.youPrefix", { text })),
    time: when(th.lastAt, now),
    dateTime: new Date(th.lastAt * 1000).toISOString(),
    unread: th.unread,
    line: lineTag(overview.lines.find((l) => l.id === th.line)),
    badge: badgeOf(th),
  }))
  const current = items.find((x) => x.id === selected)
  return (
    <div className="grid h-full min-h-0 grid-cols-[20rem_minmax(0,1fr)]">
      <div className="grid min-h-0 grid-rows-[auto_minmax(0,1fr)] border-e border-border bg-background">
        <div className="flex min-h-9.5 min-w-0 items-center gap-2 border-b border-border px-3 py-1.5">
          <SegmentedControl
            aria-label={t("inbox.calls.messages.line.label")}
            value={filter}
            onValueChange={(v) => {
              setFilter(v)
              setSelected(undefined)
            }}
            className="min-w-0 flex-1"
          >
            <SegmentedControlItem value="all">{t("inbox.calls.messages.line.all")}</SegmentedControlItem>
            {smsLines.slice(0, 3).map((l) => (
              <SegmentedControlItem key={l.id} value={l.id}>
                {shortLabel(l)}
              </SegmentedControlItem>
            ))}
          </SegmentedControl>
          <IconButton label={t("numbersp.new.write")} onClick={() => setWriting(true)}>
            <Plus aria-hidden />
          </IconButton>
        </div>
        <div className="min-h-0 overflow-y-auto">
          <SmsThreadList
            {...kitProps.smsThreadList}
            label={t("inbox.calls.messages.list.label")}
            threads={summaries}
            selectedId={selected}
            onSelect={setSelected}
            state={list.loading && !list.data ? "loading" : list.error && !list.data ? "error" : undefined}
            error={list.error ? errText(list.error) : undefined}
            onRetry={list.reload}
            emptyTitle={t("inbox.calls.messages.empty.title")}
            emptyDescription={t("inbox.calls.messages.empty.description")}
          />
        </div>
      </div>
      <div className="min-h-0">
        {current ? (
          <ThreadView
            key={current.id}
            id={current.id}
            lines={overview.lines}
            now={now}
            blocked={current.blocked || overview.blocked.includes(current.peer)}
            paused={overview.paused}
            voice={voice}
            onChanged={refresh}
          />
        ) : (
          <Empty
            icon={smsIcon}
            title={t("numbersp.thread.empty.title")}
            description={t("numbersp.thread.empty.description")}
          />
        )}
      </div>
      {writing && (
        <NewMessage
          lines={overview.lines}
          open
          onOpenChange={setWriting}
          onSent={(id) => {
            refresh()
            setSelected(id)
          }}
        />
      )}
    </div>
  )
}

function CallsTab({
  lines,
  calls,
  onChanged,
}: {
  lines: readonly NumbersLine[]
  calls: CallsOverview
  onChanged: () => void
}) {
  const settings = useSettings()
  const [error, setError] = useState<string>()
  const voice = voiceLines(calls.routes)
  const put = (key: string, v: string) => {
    setError(undefined)
    settings.put(key, v).catch((e: unknown) => setError(errText(e)))
  }
  const on = (key: string) => settings.value(key) === "true"
  return (
    <div className="grid max-w-220 min-w-0 content-start gap-5 px-5.5 pt-4 pb-8">
      <div className="grid min-w-0 gap-1.5">
        <div className="overflow-hidden rounded-lg border border-border bg-surface">
          <CallHistory
            label={t("inbox.calls.history.label")}
            lines={lines}
            voice={voice}
            outgoing={settings.value("calls.outgoingLine")}
            callBack
            searchable
            toText={textSwitch(settings.value("calls.transcribe"), undefined).on}
            showAvatars={false}
            noteVariant="line"
            emptyTitle={t("numbersp.calls.empty.title")}
            emptyDescription={t("numbersp.calls.empty.description")}
            onChanged={onChanged}
          />
        </div>
        <p className="ps-1 text-xs text-muted-foreground">
          {voice.length > 0 ? t("numbersp.calls.history.description") : noVoiceReason()}
        </p>
      </div>
      {error && <Callout tone="danger" icon={warnIcon} title={error} />}
      <SettingsGroup title={t("inbox.calls.settings.title")}>
        <SettingsRow label={t("inbox.calls.settings.answer.label")} description={laterReason()}>
          <Switch
            aria-label={t("inbox.calls.settings.answer.label")}
            checked={answerOn(settings.value("calls.agentsAnswer") ?? "")}
            onCheckedChange={(v) => put("calls.agentsAnswer", answerFromSwitch(v))}
          />
        </SettingsRow>
        <SettingsRow label={t("inbox.calls.settings.voicemail.label")} description={t("callsp.voicemail.description")}>
          <Switch
            aria-label={t("inbox.calls.settings.voicemail.label")}
            checked={on("calls.voicemail")}
            onCheckedChange={(v) => put("calls.voicemail", String(v))}
          />
        </SettingsRow>
        <SettingsRow
          label={t("inbox.calls.settings.record.label")}
          description={t("inbox.calls.settings.record.description")}
        >
          <Switch
            aria-label={t("inbox.calls.settings.record.label")}
            checked={on("calls.record")}
            onCheckedChange={(v) => put("calls.record", String(v))}
          />
        </SettingsRow>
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
    </div>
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
      .catch((e: unknown) => setError(errText(e)))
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
      .catch((e: unknown) => setError(errText(e)))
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

function forwardLabels() {
  return {
    panel: t("callsp.forward.panel"),
    agent: t("callsp.forward.agent"),
    number: (number: string) => t("callsp.forward.number", { number }),
  }
}

interface RouteDraft {
  id: string
  forwarding: boolean
  forwardTo: string
  voicemail: boolean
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
  const [route, setRoute] = useState<RouteDraft>()
  const [error, setError] = useState<string>()
  const line = lines.find((l) => l.id === picked) ?? lines[0]
  if (!line) return null
  const stored = calls.routes.find((r) => r.line === line.id)
  const draftRoute = route?.id === line.id ? route : undefined
  const draftLabel = label?.id === line.id ? label.value : line.label
  const problem = labelProblem(draftLabel)
  const value: LineSettingsValue = {
    label: draftLabel,
    forwarding: draftRoute?.forwarding ?? stored?.forwarding ?? false,
    forwardTo: draftRoute?.forwardTo ?? stored?.forwardTo ?? "panel",
    voicemail: draftRoute?.voicemail ?? stored?.voicemail ?? true,
    sms: line.sms,
  }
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
      .catch((e: unknown) => setError(errText(e)))
  }
  const saveRoute = (next: RouteDraft) => {
    setError(undefined)
    setRoute(next)
    callsRoutesSet(
      { id: next.id },
      { forwarding: next.forwarding, forwardTo: next.forwardTo || "panel", voicemail: next.voicemail },
    )
      .then(onChanged)
      .catch((e: unknown) => {
        setRoute(undefined)
        setError(errText(e))
      })
  }
  const onChange = (v: LineSettingsValue) => {
    if (v.label !== draftLabel) setLabel({ id: line.id, value: v.label })
    if (v.sms !== line.sms) save({ sms: v.sms })
    if (v.forwarding !== value.forwarding || v.forwardTo !== value.forwardTo || v.voicemail !== value.voicemail)
      saveRoute({ id: line.id, forwarding: v.forwarding, forwardTo: v.forwardTo, voicemail: v.voicemail })
  }
  return (
    <LineSettings
      {...kitProps.lineSettings}
      id={routingId}
      labels={{
        ...kitProps.lineSettings.labels,
        noVoice: t("callsp.line.noVoice"),
        voicemailDescription: t("callsp.voicemail.description"),
      }}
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
      number={line.number}
      value={value}
      onChange={onChange}
      forwardOptions={forwardOptions(calls.users, value.forwardTo, forwardLabels())}
      voiceAvailable={stored?.voice ?? false}
      smsAvailable={line.caps.includes("sms")}
      labelMaxLength={60}
      labelError={problem ? t(`inbox.calls.lineSettings.${problem}`) : undefined}
    >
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
    </LineSettings>
  )
}

const noLine = "none"

function AgentsGroup({ overview }: { overview: NumbersOverview }) {
  const settings = useSettings()
  const [error, setError] = useState<string>()
  const put = (key: string, v: string) => {
    setError(undefined)
    settings.put(key, v).catch((e: unknown) => setError(errText(e)))
  }
  const read = policyValue<ReadPolicy>(
    settings.value("numbers.agentsReadSms"),
    ["nothing", "codes", "everything"],
    "codes",
  )
  const send = policyValue<SendPolicy>(
    settings.value("numbers.agentsSendSms"),
    ["never", "auto", "ask", "replies"],
    "auto",
  )
  const answer = policyValue<AnswerPolicy>(settings.value("calls.agentsAnswer"), ["never", "unknown", "all"], "never")
  const place = policyValue<PlacePolicy>(settings.value("calls.agentsCall"), ["never", "ask", "contacts"], "never")
  return (
    <SettingsGroup title={t("inbox.calls.agents.title")}>
      {error && <Callout tone="danger" icon={warnIcon} title={error} />}
      <SettingsRow label={t("inbox.calls.agents.readSms.label")} description={t("numbersp.agents.readSms.description")}>
        <SettingsSelect
          label={t("inbox.calls.agents.readSms.aria")}
          value={read}
          options={[
            { value: "nothing", label: t("inbox.calls.agents.readSms.nothing") },
            { value: "codes", label: t("inbox.calls.agents.readSms.codes") },
            { value: "everything", label: t("inbox.calls.agents.readSms.everything") },
          ]}
          onValueChange={(v) => put("numbers.agentsReadSms", v)}
        />
      </SettingsRow>
      <SettingsRow label={t("inbox.calls.agents.sendSms.label")} description={t("numbersp.agents.sendSms.description")}>
        <SettingsSelect
          label={t("inbox.calls.agents.sendSms.aria")}
          value={send}
          options={[
            { value: "never", label: t("inbox.calls.agents.sendSms.never") },
            { value: "auto", label: t("inbox.calls.agents.sendSms.auto") },
            { value: "ask", label: t("inbox.calls.agents.sendSms.ask") },
            { value: "replies", label: t("inbox.calls.agents.sendSms.rules") },
          ]}
          onValueChange={(v) => put("numbers.agentsSendSms", v)}
        />
      </SettingsRow>
      <LimitsLink />
      <SettingsRow label={t("inbox.calls.agents.answer.label")} description={laterReason()}>
        <SettingsSelect
          label={t("inbox.calls.agents.answer.aria")}
          value={answer}
          options={[
            { value: "never", label: t("inbox.calls.agents.answer.never") },
            { value: "unknown", label: t("inbox.calls.agents.answer.unknown") },
            { value: "all", label: t("inbox.calls.agents.answer.all") },
          ]}
          onValueChange={(v) => put("calls.agentsAnswer", v)}
        />
      </SettingsRow>
      <SettingsRow label={t("inbox.calls.agents.place.label")} description={laterReason()}>
        <SettingsSelect
          label={t("inbox.calls.agents.place.aria")}
          value={place}
          options={[
            { value: "never", label: t("inbox.calls.agents.place.never") },
            { value: "ask", label: t("inbox.calls.agents.place.ask") },
            ...(place === "contacts" ? [{ value: "contacts", label: t("inbox.contacts.screening.place.saved") }] : []),
          ]}
          onValueChange={(v) => put("calls.agentsCall", v)}
        />
      </SettingsRow>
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
      .catch((e: unknown) => setError(errText(e)))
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
  lines,
  voice,
  onClose,
  onSaved,
}: {
  trunk: SipTrunk | null
  lines: readonly NumbersLine[]
  voice: readonly string[]
  onClose: () => void
  onSaved: () => void
}) {
  const [f, setF] = useState<TrunkForm>(() =>
    trunk ? trunkForm(trunk) : emptyTrunk(t("inbox.calls.services.sip.name")),
  )
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const editing = trunk !== null
  const attachable = lines.filter((l) => l.provider !== "sip" && !voice.includes(l.id))
  const set = (k: keyof TrunkForm) => (e: { target: { value: string } }) => setF((x) => ({ ...x, [k]: e.target.value }))
  const submit = () => {
    const problem = trunkProblem(f, editing)
    if (problem) {
      setError(t(`callsp.trunk.problem.${problem}`))
      return
    }
    setBusy(true)
    setError(undefined)
    const body = trunkInput(f, editing)
    ;(trunk ? callsTrunksUpdate({ id: trunk.id }, body) : callsTrunksCreate(body))
      .then(() => {
        onSaved()
        onClose()
      })
      .catch((e: unknown) => setError(errText(e)))
      .finally(() => setBusy(false))
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={trunk ? t("numbersp.account.edit.title", { name: trunk.name }) : t("callsp.trunk.title")}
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
            <Input maxLength={100} dir="auto" value={f.name} onChange={set("name")} />
          </Field>
          <div className="grid min-w-0 grid-cols-[minmax(0,1fr)_6rem_7rem] gap-2">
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
                onValueChange={(v) => setF((x) => ({ ...x, transport: v as TrunkForm["transport"] }))}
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
          <Field label={t("callsp.trunk.field.domain")} description={t("callsp.trunk.field.domainHint")}>
            <Input maxLength={253} dir="ltr" className="font-mono" value={f.domain} onChange={set("domain")} />
          </Field>
          <Field label={t("callsp.trunk.field.username")}>
            <Input maxLength={128} dir="ltr" className="font-mono" value={f.username} onChange={set("username")} />
          </Field>
          <Field label={t("callsp.trunk.field.authUser")} description={t("callsp.trunk.field.authUserHint")}>
            <Input maxLength={128} dir="ltr" className="font-mono" value={f.authUser} onChange={set("authUser")} />
          </Field>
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
          {!editing && (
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
          {!editing && f.line === newLine && (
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
      if (tr.error === "auth") return { text: t("callsp.trunk.error.auth"), tone: "danger" }
      if (tr.error === "connect") return { text: t("callsp.trunk.error.connect"), tone: "danger" }
      return { text: t("callsp.trunk.error.provider"), tone: "danger" }
  }
  return { text: t("callsp.trunk.state.off"), tone: undefined }
}

function SipAccountCard({
  account,
  trunk,
  now,
  onEdit,
  onRemove,
}: {
  account: NumbersAccount
  trunk: SipTrunk | undefined
  now: number
  onEdit: () => void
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
          <DropdownMenuSeparator />
          <DropdownMenuItem tone="danger" onSelect={onRemove}>
            {t("numbersp.account.remove.action")}
          </DropdownMenuItem>
        </MoreMenu>
      </div>
    </div>
  )
}

const autoLine = "auto"

function SipServerGroup({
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
  const [net, setNet] = useState<{ listen: string; port: string; address: string }>()
  const put = (key: string, v: string) => {
    setError(undefined)
    return settings.put(key, v).catch((e: unknown) => setError(errText(e)))
  }
  const ep = calls.endpoint
  const phones = registered(calls.users)
  const voice = voiceLines(calls.routes)
  const outgoing = settings.value("calls.outgoingLine") ?? ""
  const stored = {
    listen: settings.value("calls.sipListen") ?? "",
    port: settings.value("calls.soundPort") ?? "",
    address: settings.value("calls.publicAddress") ?? "",
  }
  const draft = net ?? stored
  const bad = listenProblem(draft.listen) || portProblem(draft.port) || addressProblem(draft.address)
  const dirty =
    net !== undefined && (net.listen !== stored.listen || net.port !== stored.port || net.address !== stored.address)
  const saveNet = () => {
    if (bad) {
      setError(t("callsp.sip.network.invalid"))
      return
    }
    setError(undefined)
    Promise.all([
      settings.put("calls.sipListen", draft.listen.trim()),
      settings.put("calls.soundPort", draft.port.trim()),
      settings.put("calls.publicAddress", draft.address.trim()),
    ])
      .then(() => {
        setNet(undefined)
        onChanged()
      })
      .catch((e: unknown) => setError(errText(e)))
  }
  const edit = (k: "listen" | "port" | "address") => (e: { target: { value: string } }) =>
    setNet({ ...draft, [k]: e.target.value })
  return (
    <SettingsGroup title={t("inbox.calls.sip.title")}>
      {error && <Callout tone="danger" icon={warnIcon} title={error} />}
      <SettingsRow
        label={t("inbox.calls.sip.endpoint.label")}
        description={
          ep.listening
            ? `${t("inbox.calls.sip.endpoint.description")} · ${ep.listen}`
            : ep.listen
              ? t("callsp.sip.noUsers")
              : t("callsp.sip.noListen")
        }
      >
        {ep.listening ? (
          <Tag tone="ok">
            <StatusDot status="ok" label={null} />
            {t("inbox.calls.sip.running")}
          </Tag>
        ) : (
          <Tag>
            <StatusDot status="off" label={null} />
            {t("callsp.sip.off")}
          </Tag>
        )}
      </SettingsRow>
      <SettingsRow label={t("inbox.calls.sip.registered")}>
        <span dir="auto" className="min-w-0 truncate text-sm text-muted-foreground" title={phones.join(", ")}>
          {phones.length > 0 ? phones.join(", ") : t("callsp.sip.nobody")}
        </span>
      </SettingsRow>
      <SettingsRow label={t("inbox.calls.sip.codecs")}>
        <code dir="ltr" className="min-w-0 truncate font-mono text-xs">
          {ep.codecs.join(", ")}
        </code>
      </SettingsRow>
      <SettingsRow
        label={t("inbox.calls.sip.encryption.label")}
        description={t("inbox.calls.sip.encryption.description")}
      >
        <Switch
          aria-label={t("inbox.calls.sip.encryption.aria")}
          checked={settings.value("calls.encryption") === "true"}
          onCheckedChange={(v) => void put("calls.encryption", String(v)).then(onChanged)}
        />
      </SettingsRow>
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
      <SettingsRow label={t("callsp.sip.network.listen")} description={t("callsp.sip.network.listenHint")}>
        <Input
          aria-label={t("callsp.sip.network.listen")}
          aria-invalid={listenProblem(draft.listen) || undefined}
          dir="ltr"
          maxLength={64}
          className="w-40 font-mono"
          value={draft.listen}
          onChange={edit("listen")}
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

function PhoneLogins({ calls, onChanged }: { calls: CallsOverview; onChanged: () => void }) {
  const [name, setName] = useState("")
  const [created, setCreated] = useState<NewSipUser>()
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const add = () => {
    const problem = userProblem(name, calls.users)
    if (problem) {
      setError(t(`callsp.users.problem.${problem}`))
      return
    }
    setBusy(true)
    setError(undefined)
    callsUsersCreate({ name: name.trim().toLowerCase() })
      .then((u) => {
        setCreated(u)
        setName("")
        onChanged()
      })
      .catch((e: unknown) => setError(errText(e)))
      .finally(() => setBusy(false))
  }
  const remove = (user: string) => {
    if (!window.confirm(t("callsp.users.removeConfirm", { name: user }))) return
    setError(undefined)
    callsUsersDelete({ id: user })
      .then(() => {
        if (created?.name === user) setCreated(undefined)
        onChanged()
      })
      .catch((e: unknown) => setError(errText(e)))
  }
  return (
    <SettingsGroup title={t("callsp.users.title")}>
      {created && (
        <Callout
          tone="success"
          icon={keyIcon}
          title={t("callsp.users.created", { name: created.name })}
          actions={
            <Button size="sm" onClick={() => setCreated(undefined)}>
              {t("callsp.dock.dismiss")}
            </Button>
          }
        >
          <div className="grid min-w-0 gap-2">
            <span>{t("callsp.users.once")}</span>
            <CopyField
              {...kitProps.copyField}
              label={t("callsp.users.password")}
              value={created.password}
              masked
              onCopy={(v) => void navigator.clipboard.writeText(v)}
            />
          </div>
        </Callout>
      )}
      {calls.users.map((u) => (
        <SettingsRow
          key={u.name}
          label={<bdi>{u.name}</bdi>}
          description={
            u.contacts.length > 0 ? t("callsp.users.online", { count: u.contacts.length }) : t("callsp.users.offline")
          }
        >
          <Button size="sm" variant="ghost" onClick={() => remove(u.name)}>
            {t("callsp.users.remove")}
          </Button>
        </SettingsRow>
      ))}
      <SettingsRow label={t("callsp.users.add")} description={error ?? t("callsp.users.addHint")}>
        <form
          className="flex min-w-0 items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            add()
          }}
        >
          <Input
            aria-label={t("callsp.users.name")}
            aria-invalid={error ? true : undefined}
            dir="ltr"
            maxLength={32}
            className="w-40 font-mono"
            placeholder={t("callsp.users.placeholder")}
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <Button type="submit" size="sm" variant="primary" disabled={busy || !name.trim()}>
            <Plus aria-hidden />
            {t("callsp.users.addAction")}
          </Button>
        </form>
      </SettingsRow>
    </SettingsGroup>
  )
}

function callsDetail(l: NumbersLine, calls: CallsOverview): string {
  const route = calls.routes.find((r) => r.line === l.id)
  const opts: ForwardOption[] = forwardOptions(calls.users, route?.forwardTo ?? "", forwardLabels())
  const sum = routeSummary(route, l.caps.includes("voice"), opts)
  if (sum.kind === "none") return t("numbersp.line.none")
  if (sum.kind === "noAccount") return t("callsp.line.noAccount")
  if (sum.kind === "panel") return sum.voicemail ? t("callsp.line.panelVoicemail") : t("callsp.line.panel")
  return sum.voicemail ? t("callsp.line.forwardVoicemail", { to: sum.to }) : t("callsp.line.forward", { to: sum.to })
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
  const [sipEditing, setSipEditing] = useState<{ trunk: SipTrunk | null }>()
  const [releasing, setReleasing] = useState<NumbersLine>()
  const [showUsage, setShowUsage] = useState<NumbersLine>()
  const [picked, setPicked] = useState(overview.lines[0]?.id ?? "")
  const [error, setError] = useState<string>()
  const voice = voiceLines(calls.routes)
  const run = (p: Promise<unknown>) => {
    setError(undefined)
    p.then(onChanged).catch((e: unknown) => setError(errText(e)))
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
                  onRemove={() => removeSip(a)}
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
                  onCopy={(v) => void navigator.clipboard.writeText(v)}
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
      <SipServerGroup calls={calls} lines={overview.lines} onChanged={onChanged} />
      <PhoneLogins calls={calls} onChanged={onChanged} />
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
          key={sipEditing.trunk?.id ?? "new"}
          trunk={sipEditing.trunk}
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

export default function Page() {
  const [tab, setTab] = useState<Tab>("sms")
  const ov = useQuery("numbers:overview", () => numbersOverview(), 60_000)
  const usage = useQuery("numbers:usage", () => numbersUsage(), 120_000)
  const cq = useQuery("calls:overview", () => callsOverview(), 30_000)
  const calls = cq.data ?? emptyCalls
  const voice = voiceLines(calls.routes)
  const reload = () => {
    ov.reload()
    usage.reload()
    cq.reload()
  }
  const tabs = useMemo(
    () => (
      <SegmentedControl aria-label={t("inbox.calls.tabs.label")} value={tab} onValueChange={(v) => setTab(v as Tab)}>
        <SegmentedControlItem value="sms">{t("inbox.calls.tabs.messages")}</SegmentedControlItem>
        <SegmentedControlItem value="calls">{t("inbox.calls.tabs.calls")}</SegmentedControlItem>
        <SegmentedControlItem value="lines">{t("inbox.calls.tabs.lines")}</SegmentedControlItem>
      </SegmentedControl>
    ),
    [tab],
  )
  const data = ov.data
  let body: ReactNode = null
  if (ov.error && !data) body = <LoadError {...kitProps.loadError} onRetry={ov.reload} />
  else if (data)
    body =
      tab === "sms" ? (
        <MessagesTab overview={data} voice={voice} onChanged={reload} />
      ) : tab === "calls" ? (
        <CallsTab lines={data.lines} calls={calls} onChanged={reload} />
      ) : (
        <LinesTab overview={data} calls={calls} usage={usage.data} onChanged={reload} />
      )
  return (
    <PageShell
      section="sip"
      title={t("inbox.calls.title")}
      subtitle={t("inbox.calls.subtitle")}
      tabs={tabs}
      status={status(data, usage.data)}
    >
      {body}
    </PageShell>
  )
}
