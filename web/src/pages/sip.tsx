import {
  Button,
  Callout,
  CallList,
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
  SmsThreadList,
  Tag,
  Textarea,
  type CallEntry,
  type SmsThreadSummary,
  type ThreadMessage,
} from "@popcan/ui"
import { Cloud, KeyRound, MessageSquare, Phone, Plus, TriangleExclamationPoint } from "lucide-react"
import { useMemo, useState, type ReactNode } from "react"
import {
  numbersAccountsCreate,
  numbersAccountsDelete,
  numbersAccountsRefresh,
  numbersAccountsUpdate,
  numbersBlock,
  numbersCalls,
  numbersLinesUpdate,
  numbersOverview,
  numbersSend,
  numbersThreadsGet,
  numbersThreadsList,
  numbersThreadsUpdate,
  type NumbersAccount,
  type NumbersLine,
  type NumbersOverview,
  type SmsThread,
} from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { when } from "../lib/format"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import {
  callDirection,
  canSms,
  connectInput,
  connectProblem,
  emptyConnect,
  fieldsOf,
  hookURL,
  normalizePeer,
  preview,
  providers,
  shortLabel,
  validPeer,
  type ConnectForm,
  type Provider,
} from "./sip-model"

type Tab = "sms" | "calls" | "lines"

const warnIcon = <TriangleExclamationPoint />
const smsIcon = <MessageSquare />
const phoneIcon = <Phone />
const cloudIcon = <Cloud />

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

function ThreadView({
  id,
  lines,
  now,
  blocked,
  onChanged,
}: {
  id: string
  lines: readonly NumbersLine[]
  now: number
  blocked: boolean
  onChanged: () => void
}) {
  const q = useQuery(`sms:${id}`, () => numbersThreadsGet({ id }))
  const [draft, setDraft] = useState("")
  const [sending, setSending] = useState(false)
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
            source={t("inbox.calls.thread.codeSource", { name: th?.peer ?? "" })}
            onCopy={() => void navigator.clipboard.writeText(m.code ?? "")}
          />
        ) : undefined,
      })),
    [th, now],
  )
  if (q.error && !th) return <LoadError {...kitProps.loadError} onRetry={q.reload} />
  if (!th) return null
  const line = lines.find((l) => l.id === th.line)
  const sms = line ? canSms(line) : false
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
  return (
    <div className="grid h-full min-h-0 grid-rows-[auto_minmax(0,1fr)_auto]">
      <div className="flex min-h-9.5 min-w-0 flex-wrap items-center gap-2 border-b border-border px-3 py-1.5">
        <span dir="ltr" className="min-w-0 flex-1 truncate text-start font-mono text-sm font-medium tabular-nums">
          {th.peer}
        </span>
        {lineTag(line)}
        <MoreMenu label={t("common.action.more")}>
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
            label={t("inbox.calls.thread.label", { name: th.peer })}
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
        sending={sending}
        error={error}
        placeholder={sms ? t("inbox.calls.composer.placeholder") : t("inbox.calls.composer.noSms")}
        disabled={!sms}
        disabledReason={t("inbox.calls.composer.noSmsReason")}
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
      .then((d) => {
        onOpenChange(false)
        onSent(d.id)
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
            <Field label={t("numbersp.new.to")}>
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

function MessagesTab({ overview, onChanged }: { overview: NumbersOverview; onChanged: () => void }) {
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
    contact: th.peer,
    preview: preview(th, (text) => t("inbox.calls.messages.youPrefix", { text })),
    time: when(th.lastAt, now),
    dateTime: new Date(th.lastAt * 1000).toISOString(),
    unread: th.unread,
    line: lineTag(overview.lines.find((l) => l.id === th.line)),
    badge: badgeOf(th),
  }))
  const select = (id: string) => {
    setSelected(id)
    const th = items.find((x) => x.id === id)
    if (th && th.unread > 0) void numbersThreadsUpdate({ id }, { unread: false }).then(refresh)
  }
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
            onSelect={select}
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

function CallsTab({ lines }: { lines: readonly NumbersLine[] }) {
  const now = useNow(60_000)
  const q = useQuery("numbers:calls", () => numbersCalls({ limit: 100 }), 60_000)
  const calls: CallEntry[] = (q.data?.items ?? []).map((c) => ({
    id: c.id,
    name: c.peer,
    number: c.peer,
    direction: callDirection(c),
    time: when(c.at, now),
    dateTime: new Date(c.at * 1000).toISOString(),
    durationSeconds: c.duration,
    line: lineTag(lines.find((l) => l.id === c.line)),
  }))
  return (
    <div className="grid max-w-220 min-w-0 content-start gap-5 px-5.5 pt-4 pb-8">
      <div className="overflow-hidden rounded-lg border border-border bg-surface">
        <CallList
          {...kitProps.callList}
          label={t("inbox.calls.history.label")}
          calls={calls}
          showAvatars={false}
          noteVariant="line"
          state={q.loading && !q.data ? "loading" : q.error && !q.data ? "error" : undefined}
          error={q.error ? errText(q.error) : undefined}
          onRetry={q.reload}
          emptyTitle={t("numbersp.calls.empty.title")}
          emptyDescription={t("numbersp.calls.empty.description")}
        />
      </div>
    </div>
  )
}

function AccountEditor({
  account,
  provider,
  onClose,
  onSaved,
}: {
  account: NumbersAccount | null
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
        }
      : emptyConnect(provider, t(`numbersp.provider.${provider}`)),
  )
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const need = fieldsOf(f.provider)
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
  const providerName = t(`numbersp.provider.${f.provider}`)
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={
          account
            ? t("numbersp.account.edit.title", { name: account.name })
            : t("numbersp.account.connect.title", { provider: providerName })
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
          {need.account && (
            <Field label={t(`numbersp.account.field.account.${f.provider}`)}>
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

const serviceDetail: Record<Provider, string> = {
  zadarma: "numbersp.service.zadarma",
  twilio: "inbox.calls.services.twilio",
  telnyx: "inbox.calls.services.telnyx",
}

function LinesTab({ overview, onChanged }: { overview: NumbersOverview; onChanged: () => void }) {
  const now = useNow(60_000)
  const [editing, setEditing] = useState<{ account: NumbersAccount | null; provider: Provider }>()
  const [error, setError] = useState<string>()
  const run = (p: Promise<unknown>) => {
    setError(undefined)
    p.then(onChanged).catch((e: unknown) => setError(errText(e)))
  }
  const accountName = (id: string) => overview.accounts.find((a) => a.id === id)?.name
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
                provider={accountName(l.account) ?? t(`numbersp.provider.${l.provider}`)}
                kind={l.caps.includes("voice") ? "voice" : "sms"}
                accent={l.accent}
                capabilities={l.caps.map((c) =>
                  c === "sms" ? t("inbox.calls.line.capability.sms") : t("inbox.calls.line.capability.voice"),
                )}
                enabled={l.enabled}
                onEnabledChange={(enabled) =>
                  run(numbersLinesUpdate({ id: l.id }, { label: l.label, accent: l.accent, enabled }))
                }
              />
            ))}
          </div>
        )}
      </section>
      {overview.accounts.length > 0 && (
        <section className="grid min-w-0 gap-2">
          <h2 className="min-w-0 truncate ps-1 text-label font-semibold text-muted-foreground">
            {t("numbersp.accounts.title")}
          </h2>
          {overview.accounts.map((a) => (
            <div key={a.id} className="grid min-w-0 gap-2 rounded-lg border border-border bg-surface p-3">
              <div className="flex min-w-0 flex-wrap items-center gap-2">
                <IconTile icon={cloudIcon} tone={a.error ? "warn" : "primary"} />
                <span className="grid min-w-0 flex-1 leading-snug">
                  <span dir="auto" className="min-w-0 truncate text-sm font-medium">
                    {a.name}
                  </span>
                  <span className="min-w-0 truncate text-label text-muted-foreground">
                    {t(`numbersp.provider.${a.provider}`)}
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
                    {t("numbersp.account.remove")}
                  </DropdownMenuItem>
                </MoreMenu>
              </div>
              <CopyField
                {...kitProps.copyField}
                label={t("numbersp.account.hook.label")}
                value={hookURL(window.location.origin, a.hookPath)}
                onCopy={(v) => void navigator.clipboard.writeText(v)}
              />
              <p className="text-xs text-muted-foreground">
                {t("numbersp.account.hook.description")}
                {a.polls ? ` ${t("numbersp.account.hook.polls")}` : ""}
              </p>
            </div>
          ))}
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
        </div>
      </section>
      {editing && (
        <AccountEditor
          key={editing.account?.id ?? editing.provider}
          account={editing.account}
          provider={editing.provider}
          onClose={() => setEditing(undefined)}
          onSaved={onChanged}
        />
      )}
    </div>
  )
}

export default function Page() {
  const [tab, setTab] = useState<Tab>("sms")
  const ov = useQuery("numbers:overview", () => numbersOverview(), 60_000)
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
        <MessagesTab overview={data} onChanged={ov.reload} />
      ) : tab === "calls" ? (
        <CallsTab lines={data.lines} />
      ) : (
        <LinesTab overview={data} onChanged={ov.reload} />
      )
  return (
    <PageShell
      section="sip"
      title={t("inbox.calls.title")}
      subtitle={t("inbox.calls.subtitle")}
      tabs={tabs}
      status={t("numbersp.status", {
        lines: data?.lines.filter((l) => l.enabled).length ?? 0,
        conversations: data?.threads ?? 0,
        unread: data?.unread ?? 0,
      })}
    >
      {body}
    </PageShell>
  )
}
