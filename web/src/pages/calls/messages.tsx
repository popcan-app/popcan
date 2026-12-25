import {
  Button,
  Callout,
  CodeCard,
  Dialog,
  DialogContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  Empty,
  Field,
  IconButton,
  Input,
  LineTag,
  LoadError,
  MessageThread,
  MoreMenu,
  PhoneLayout,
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
  type SmsThreadSummary,
  type ThreadMessage,
} from "@popcan/ui"
import { Ban, KeyRound, MessageSquare, Phone, Plus, TriangleExclamationPoint } from "lucide-react"
import { useEffect, useEffectEvent, useMemo, useRef, useState, type ReactNode } from "react"
import {
  contactsCreate,
  numbersBlock,
  numbersDraft,
  numbersSend,
  numbersThreadsGet,
  numbersThreadsList,
  numbersThreadsUpdate,
  type NumbersLine,
  type NumbersOverview,
  type SmsThread,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { copy, errorText } from "../../lib/act"
import { when } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useKeptText } from "../../lib/kept-text"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { usePhone } from "../../shell/phone"
import { callable } from "./calls-model"
import {
  canSms,
  displayName,
  normalizePeer,
  preview,
  readsNow,
  shortLabel,
  shownMessages,
  validPeer,
} from "../numbers/numbers-model"
import { talkPath } from "./paths"

const warnIcon = <TriangleExclamationPoint />
const smsIcon = <MessageSquare />
const noVoiceReason = () => t("callsp.noVoice")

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
  const [draft, setDraft] = useKeptText(`talk:${id}`)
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
            onCopy={() => copy(m.code ?? "")}
          />
        ) : undefined,
        note: m.blocked ? (
          <>
            <Ban aria-hidden />
            <span className="min-w-0">
              {m.blockedReason === "blocked" ? t("numbersp.thread.refusedNote") : t("numbersp.thread.blockedNote")}
            </span>
          </>
        ) : m.status ? (
          <>
            <TriangleExclamationPoint aria-hidden />
            <span className="min-w-0">
              {m.status === "partial"
                ? t("numbersp.thread.partialNote")
                : m.status === "unsure"
                  ? t("numbersp.thread.unsureNote")
                  : t("numbersp.thread.failedNote")}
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
    }).catch((e: unknown) => setError(errorText(e)))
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
      .catch((e: unknown) => setError(errorText(e)))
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

const open = (id?: string) => navigate(talkPath(id))

export function Messages({
  overview,
  voice,
  talk,
  tools,
  onChanged,
}: {
  overview: NumbersOverview
  voice: readonly string[]
  /** The conversation that is open. */
  talk?: string
  /** What stands above the list of conversations. */
  tools?: ReactNode
  onChanged: () => void
}) {
  const now = useNow(60_000)
  const [filter, setFilter] = useState("all")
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
  const current = items.find((x) => x.id === talk)
  return (
    <>
      <PhoneLayout
        {...kitProps.phoneLayout}
        view={current ? "detail" : "list"}
        onBack={() => open()}
        listWidth="20rem"
        listLabel={t("inbox.calls.messages.list.label")}
        detailLabel={t("numbersp.thread.label")}
        list={
          <div className="grid h-full min-h-0 grid-rows-[auto_auto_minmax(0,1fr)]">
            <div className="min-w-0 px-3 pt-2">{tools}</div>
            <div className="flex min-h-9.5 min-w-0 items-center gap-2 border-b border-border px-3 py-1.5">
              <SegmentedControl
                aria-label={t("inbox.calls.messages.line.label")}
                value={filter}
                onValueChange={(v) => {
                  setFilter(v)
                  open()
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
                selectedId={talk}
                onSelect={open}
                state={list.loading && !list.data ? "loading" : list.error && !list.data ? "error" : undefined}
                error={list.error ? errorText(list.error) : undefined}
                onRetry={list.reload}
                emptyTitle={t("inbox.calls.messages.empty.title")}
                emptyDescription={t("inbox.calls.messages.empty.description")}
              />
            </div>
          </div>
        }
        detail={
          current ? (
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
          )
        }
      />
      {writing && (
        <NewMessage
          lines={overview.lines}
          open
          onOpenChange={setWriting}
          onSent={(id) => {
            refresh()
            open(id)
          }}
        />
      )}
    </>
  )
}
