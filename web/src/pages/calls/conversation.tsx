import {
  Button,
  cn,
  ContactAvatar,
  Empty,
  LoadError,
  LoadMore,
  MoreMenu,
  Skeleton,
  TalkTimeline,
  TextButton,
  type MoreMenuItem,
  type TalkCall,
  type TalkCallKind,
  type TalkDay,
  type TalkItem,
} from "@popcan/ui"
import { Ban, Mail, MessageSquare, Phone, RotateCw, Trash, UserPlus, UserRound } from "lucide-react"
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import {
  callsDelete,
  callsTranscribe,
  contactsCreate,
  conversationsDelete,
  conversationsList,
  conversationsUpdate,
  numbersBlock,
  numbersSend,
  type CallRecord,
  type ConversationDetail,
  type ConversationEvent,
  type NumbersLine,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, errorText } from "../../lib/act"
import { clock } from "../../lib/format"
import { navigate } from "../../lib/router"
import { chatPath } from "../addresses"
import { canSms } from "../numbers/numbers-model"
import { OnLine, Quiet, Soft, touch, touchIcon, useCopied } from "./bits"
import { callable, calledByName } from "./calls-model"
import { CannotReply, Composer } from "./composer"
import { contactOf, digitsOf } from "./contact-of"
import { AddContactDialog, DeleteCallDialog, DeleteTalkDialog, TextAgainDialog } from "./dialogs"
import { contactPath, CONTACTS_PATH, NUMBERS_PATH, talkPath } from "./paths"
import { useCallPlayer, type OnePlayer } from "./player"
import {
  avatarName,
  byDay,
  callDetail,
  codeOf,
  HIDDEN,
  isExtension,
  kindOf,
  samePeer,
  talkName,
  type CallKind,
} from "./recent-model"
import { Recording, Transcript } from "./recording"
import { useTalk } from "./use-talk"

const shownKind: Record<CallKind, TalkCallKind> = {
  in: "in",
  out: "out",
  missed: "missed",
  voicemail: "voicemail",
  blocked: "blocked",
  failed: "failed",
  number: "in",
  voice: "in",
}

const SENDING = "sending"

export interface TalkLines {
  lines: readonly NumbersLine[]
  /** The lines that can call. */
  voice: readonly string[]
  paused: boolean
  toText: boolean
}

interface Going {
  text: string
  at: number
  /** The message it is sent again in place of. */
  replace?: string
  /** What was shown when the server had taken it: it leaves once something newer is shown. */
  before?: ConversationDetail
}

type Asked = { is: "talk" } | { is: "call"; call: CallRecord } | { is: "again"; call: string } | { is: "contact" }

type Head = Pick<ConversationDetail, "peer" | "name">

export function Where({ talk, line }: { talk: Head; line: NumbersLine | undefined }) {
  return (
    <span className="flex min-w-0 items-center gap-1.5 text-xs font-normal tracking-normal text-muted-foreground">
      {talk.peer !== HIDDEN && talk.name?.trim() && (
        <span dir="ltr" className="min-w-0 truncate tabular-nums">
          {talk.peer}
        </span>
      )}
      <OnLine line={line} />
    </span>
  )
}

/** The name, the number and the buttons of a conversation: in its own line, or in the page's header on a narrow screen. */
export interface TalkHead {
  name: string
  where: ReactNode
  tools: ReactNode
}

export function HeadLine({ talk, head }: { talk: Head; head: TalkHead }) {
  return (
    <div className="flex min-h-16 min-w-0 shrink-0 items-center gap-3 border-b border-border ps-6 pe-4">
      <ContactAvatar name={avatarName(talk)} seed={talk.peer} size="lg" />
      <div className="grid min-w-0 flex-1">
        <h2 dir="auto" className="truncate text-base font-medium" title={head.name}>
          {head.name}
        </h2>
        {head.where}
      </div>
      {head.tools}
    </div>
  )
}

function Loading() {
  return (
    <div role="status" aria-label={t("app.loading")} className="mx-auto grid w-full max-w-180 gap-4 px-4 pt-10 md:px-6">
      <Skeleton className="h-10 w-3/5 rounded-3xl" />
      <Skeleton className="h-10 w-2/5 justify-self-end rounded-3xl" />
      <Skeleton className="h-16 w-4/5 rounded-3xl" />
    </div>
  )
}

/** The other side was not told about the recording, so there is none. */
const unheard = (call: CallRecord) => call.notice === "failed" && !call.media

function CallNote({ call }: { call: CallRecord }) {
  const detail = callDetail(call)
  const { task } = call
  return (
    <>
      {detail && <span className="block">{detail}</span>}
      {unheard(call) && <span className="block">{t("callsp.history.noticeFailed")}</span>}
      {task && !task.chat && <span className="block">{t("callsp.talk.note.task", { task: task.title })}</span>}
      {task?.chat && (
        <span className="block">
          {t("callsp.talk.note.taskLink")}{" "}
          <a href={chatPath(task.chat)} dir="auto" className="text-foreground underline underline-offset-2">
            {task.title}
          </a>
        </span>
      )}
    </>
  )
}

function CallBody({
  call,
  name,
  player,
  toText,
  onAsk,
}: {
  call: CallRecord
  name: string
  player: OnePlayer
  toText: boolean
  onAsk: () => void
}) {
  const { media, transcript } = call
  if (!media) return null
  const label = t("callsp.record.label", { kind: t(`callsp.kind.${kindOf(call)}`), time: clock(call.at) })
  return (
    <div
      className={cn(
        "-mx-3 grid min-w-0 gap-3 rounded-3xl border border-transparent px-3 transition-colors duration-150 md:-ms-15",
        player.started && "border-border py-3",
      )}
    >
      <Recording label={label} media={media} player={player} />
      {(media.startMissed || call.notice === "failed" || transcript) && (
        <div className="grid min-w-0 gap-3 md:ps-12">
          {media.startMissed && <Quiet>{t("callsp.history.startMissed")}</Quiet>}
          {call.notice === "failed" && <Quiet>{t("callsp.history.noticeFailed")}</Quiet>}
          {transcript && (
            <Transcript
              call={call.id}
              brief={transcript}
              name={name}
              sides={media.sides}
              allowed={toText}
              player={player}
              onAsk={onAsk}
            />
          )}
        </div>
      )}
    </div>
  )
}

function Phishing({ onBlock }: { onBlock: () => void }) {
  return (
    <div role="note" className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-3 rounded-3xl bg-danger-soft p-4">
      <div className="grid min-w-0 flex-1 basis-64 gap-1">
        <p className="text-base font-medium text-danger">{t("callsp.lure.title")}</p>
        <p className="text-sm">{t("callsp.lure.text")}</p>
        <p className="text-xs text-muted-foreground">{t("callsp.lure.block")}</p>
      </div>
      <Button variant="danger" className={cn("min-h-8 px-3.5", touch)} onClick={onBlock}>
        {t("callsp.talk.block")}
      </Button>
    </div>
  )
}

const toNumbers = () => navigate(NUMBERS_PATH)

function Foot({
  talk,
  line,
  lines,
  onUnblock,
  onOtherLine,
  onSend,
}: {
  talk: ConversationDetail
  line: NumbersLine | undefined
  lines: TalkLines
  onUnblock: () => void
  onOtherLine: () => void
  onSend: (text: string) => Promise<string | undefined>
}) {
  if (talk.peer === HIDDEN)
    return (
      <CannotReply
        title={t("callsp.foot.hidden.title")}
        action={<Soft onClick={toNumbers}>{t("callsp.foot.blocking")}</Soft>}
      >
        {t("callsp.foot.hidden.text")}
      </CannotReply>
    )
  if (talk.blocked)
    return (
      <CannotReply
        title={t("callsp.foot.blocked.title")}
        action={<Soft onClick={onUnblock}>{t("callsp.foot.unblock")}</Soft>}
      >
        {t("callsp.foot.blocked.text")}
      </CannotReply>
    )
  if (!line || !canSms(line)) {
    const other = !isExtension(line) && callable(talk.peer) && lines.lines.some(canSms)
    return (
      <CannotReply
        title={t("callsp.foot.noSms.title")}
        action={other ? <Soft onClick={onOtherLine}>{t("callsp.foot.noSms.other")}</Soft> : undefined}
      >
        {isExtension(line) ? t("callsp.foot.noSms.extension") : t("callsp.foot.noSms.text")}
      </CannotReply>
    )
  }
  if (lines.paused)
    return (
      <CannotReply
        title={t("callsp.foot.paused.title")}
        action={<Soft onClick={toNumbers}>{t("callsp.foot.paused.action")}</Soft>}
      >
        {t("callsp.foot.paused.text")}
      </CannotReply>
    )
  return (
    <Composer key={talk.peer} name={talkName(talk)} peer={talk.peer} line={line} thread={talk.thread} onSend={onSend} />
  )
}

/** Sends a message. A provider that did not take it leaves it in the conversation, where it can be sent again. */
export async function sendSms(
  line: string,
  to: string,
  text: string,
  replace?: string,
): Promise<{ thread?: string; problem?: string }> {
  try {
    const r = await numbersSend({ line, to, text, replace })
    if (r.status === "pending") return { problem: r.note ?? t("app.error") }
    return { thread: r.thread?.id }
  } catch (e) {
    return e instanceof ApiError && e.status === 502 ? {} : { problem: errorText(e) }
  }
}

/** The conversation with a number on a line, if there is one. */
export async function findTalk(line: string, peer: string): Promise<string | undefined> {
  const found = await conversationsList({ line, q: digitsOf(peer) || peer.slice(0, 100), limit: 50 })
  return found.items.find((c) => samePeer(c.peer, peer))?.id
}

export function Conversation({
  id,
  at,
  now,
  lines,
  onCall,
  onCallBack,
  onOtherLine,
  onShown,
  onChanged,
  onClose,
  children,
}: {
  id: string
  at?: string
  now: number
  lines: TalkLines
  onCall: (line: string, peer: string) => void
  onCallBack: (call: string) => void
  onOtherLine: (peer: string) => void
  /** The id the list has this conversation under. */
  onShown: (id: string) => void
  /** Something changed that the list shows too. */
  onChanged: () => void
  onClose: () => void
  /** Places the head of the conversation and the rest of it. */
  children: (head: TalkHead | undefined, talk: Head | undefined, body: ReactNode) => ReactNode
}) {
  const talk = useTalk(id, at, onChanged)
  const playerOf = useCallPlayer()
  const copied = useCopied()
  const [asked, setAsked] = useState<Asked>()
  const [going, setGoing] = useState<Going>()
  const scroller = useRef<HTMLDivElement>(null)
  const { q, pages, fresh } = talk
  const data = q.data
  const { events } = pages
  const own = data?.id
  useEffect(() => {
    if (own) onShown(own)
  }, [own, onShown])
  const lastId = events.at(-1)?.id
  const ready = data !== undefined
  const sent = going?.before !== undefined && going.before !== data
  const outbox = sent || going?.replace ? undefined : going
  const resent = sent ? undefined : going?.replace
  const sending = outbox !== undefined
  const low = useRef(true)
  const shown = useRef(data)
  useEffect(() => {
    shown.current = data
  }, [data])
  useEffect(() => {
    const box = scroller.current
    if (!box || !ready) return
    const target = at ? box.querySelector<HTMLElement>(`[data-item="${CSS.escape(at)}"]`) : null
    box.scrollTop = target ? target.offsetTop - 56 : box.scrollHeight
    low.current = !target
  }, [at, ready])
  useEffect(() => {
    const box = scroller.current
    if (box && lastId && (sending || low.current)) box.scrollTop = box.scrollHeight
  }, [lastId, sending])

  const calls = useMemo(() => new Map(events.flatMap((e) => (e.call ? [[e.id, e.call] as const] : []))), [events])
  const reload = () => {
    q.reload()
    onChanged()
  }
  if (!data) {
    const gone = q.error instanceof ApiError && q.error.status === 404
    return children(
      undefined,
      undefined,
      gone ? (
        <Empty
          className="grid h-full content-center"
          title={t("callsp.talk.gone.title")}
          description={t("callsp.talk.gone.description")}
          action={
            <Soft className="mt-2" onClick={onClose}>
              {t("callsp.recent.back")}
            </Soft>
          }
        />
      ) : q.error ? (
        <LoadError
          {...kitProps.loadError}
          className="m-4 max-md:[&_button]:min-h-11"
          title={t("callsp.talk.error")}
          onRetry={q.reload}
        />
      ) : (
        <Loading />
      ),
    )
  }

  const name = talkName(data)
  const line = lines.lines.find((l) => l.id === data.line)
  const known = Boolean(data.name?.trim())
  const hidden = data.peer === HIDDEN
  const byName = calledByName(data.peer)
  const canCall =
    !hidden &&
    !data.blocked &&
    (byName ? lines.voice.includes(data.line) : lines.voice.length > 0 && callable(data.peer))
  const lastCall = events.findLast((e) => e.call)?.id
  const callThem = () => {
    if (byName && lastCall) onCallBack(lastCall)
    else onCall(data.line, data.peer)
  }
  const block = () => void attempt(() => numbersBlock({ number: data.peer, blocked: !data.blocked }).then(reload))
  const openContact = () =>
    void attempt(async () => {
      const contact = await contactOf(data.peer, data.name)
      navigate(contact ? contactPath(contact.id) : CONTACTS_PATH)
    })
  const markUnread = () =>
    void attempt(() =>
      conversationsUpdate({ id }, { unread: true }).then(() => {
        onChanged()
        onClose()
      }),
    )
  const items: MoreMenuItem[] = [
    ...(hidden || byName
      ? []
      : [
          known
            ? {
                id: "contact",
                label: t("callsp.talk.openContact"),
                icon: <UserRound aria-hidden />,
                onSelect: openContact,
              }
            : {
                id: "contact",
                label: t("callsp.talk.addContact"),
                icon: <UserPlus aria-hidden />,
                onSelect: () => setAsked({ is: "contact" }),
              },
        ]),
    { id: "unread", label: t("callsp.talk.markUnread"), icon: <Mail aria-hidden />, onSelect: markUnread },
    ...(hidden || (byName && !data.blocked)
      ? []
      : [
          {
            id: "block",
            label: data.blocked ? t("callsp.talk.unblock") : t("callsp.talk.block"),
            icon: <Ban aria-hidden />,
            onSelect: block,
          },
        ]),
    {
      id: "delete",
      label: t("callsp.talk.delete"),
      icon: <Trash aria-hidden />,
      tone: "danger",
      separated: true,
      onSelect: () => setAsked({ is: "talk" }),
    },
  ]
  const head: TalkHead = {
    name,
    where: <Where talk={data} line={line} />,
    tools: (
      <span className="flex shrink-0 items-center gap-1">
        {canCall && (
          <Soft aria-label={t("callsp.talk.callName", { name })} onClick={callThem}>
            <Phone aria-hidden />
            <span className="max-md:hidden">{t("callsp.talk.call")}</span>
          </Soft>
        )}
        <MoreMenu size="md" label={t("callsp.talk.more", { name })} items={items} className={touchIcon} />
      </span>
    ),
  }

  const send = async (text: string, replace?: string) => {
    const goes = { text, replace, at: Math.floor(Date.now() / 1000) }
    setGoing(goes)
    const { problem } = await sendSms(data.line, data.peer, text, replace)
    if (at && !problem) navigate(talkPath(id), true)
    setGoing(problem ? undefined : { ...goes, before: shown.current })
    reload()
    return problem
  }
  const retry = (event: string, text: string) =>
    void attempt(async () => {
      const problem = await send(text, event)
      if (problem) throw new Error(problem)
    })
  const mayRetry = !data.blocked && !lines.paused && line !== undefined && canSms(line)
  const toItem = (e: ConversationEvent): TalkItem => {
    const { sms, call } = e
    if (sms) {
      const unsure = sms.status === "unsure" && resent !== e.id
      return {
        type: "message",
        id: e.id,
        direction: sms.direction,
        text: sms.text,
        time: clock(e.at),
        code: sms.code,
        state:
          resent === e.id ? "sending" : sms.status === "failed" || sms.status === "partial" ? sms.status : undefined,
        note: sms.blocked ? (
          sms.blocked === "spam" ? (
            t("callsp.talk.note.spam")
          ) : (
            t("callsp.talk.refused")
          )
        ) : unsure ? (
          <>
            {t("callsp.talk.unsure")}{" "}
            {mayRetry && <TextButton onClick={() => retry(e.id, sms.text)}>{t("callsp.talk.sendAgain")}</TextButton>}
          </>
        ) : undefined,
      }
    }
    const kind = call ? kindOf(call) : "in"
    const seconds = call ? call.duration || call.media?.seconds : undefined
    return {
      type: "call",
      id: e.id,
      kind: shownKind[kind],
      time: clock(e.at),
      seconds: seconds || undefined,
      fresh: fresh.has(e.id),
      code: call && codeOf(call),
      note: call && (callDetail(call) || call.task || unheard(call)) ? <CallNote call={call} /> : undefined,
    }
  }
  const days: TalkDay[] = byDay(outbox ? [...events, { id: SENDING, kind: "sms", at: outbox.at }] : events, now).map(
    (d) => ({
      id: d.id,
      label: d.label,
      items: d.events.map((e) =>
        e.id === SENDING && outbox
          ? {
              type: "message",
              id: SENDING,
              direction: "out",
              text: outbox.text,
              time: clock(outbox.at),
              state: "sending",
            }
          : toItem(e),
      ),
    }),
  )
  const ask = (call: string) => void attempt(() => callsTranscribe({ id: call }).then(q.reload))
  const callMenu = (item: TalkCall): MoreMenuItem[] => {
    const call = calls.get(item.id)
    if (!call) return []
    const state = call.transcript?.state
    return [
      ...(call.media && lines.toText && state !== "writing" && (state !== "waiting" || call.transcript?.problem)
        ? [
            {
              id: "text",
              label: state ? t("callsp.talk.menu.textAgain") : t("callsp.talk.menu.text"),
              icon: <RotateCw aria-hidden />,
              onSelect: () => (state === "done" ? setAsked({ is: "again", call: call.id }) : ask(call.id)),
            },
          ]
        : []),
      {
        id: "delete",
        label:
          item.kind === "voicemail"
            ? t("callsp.talk.menu.deleteVoicemail")
            : call.media
              ? t("callsp.talk.menu.deleteRecorded")
              : t("callsp.talk.menu.deleteCall"),
        icon: <Trash aria-hidden />,
        tone: "danger",
        separated: true,
        onSelect: () => setAsked({ is: "call", call }),
      },
    ]
  }
  const last = events.at(-1)
  const heldBack = !data.blocked && (last?.sms?.blocked === "spam" || last?.call?.blockedReason === "spam")
  const other = known ? name : t("callsp.transcript.them")
  const close = () => setAsked(undefined)

  const body = (
    <>
      <div
        ref={scroller}
        onScroll={(e) => {
          const { scrollHeight, scrollTop, clientHeight } = e.currentTarget
          low.current = scrollHeight - scrollTop - clientHeight < 80
        }}
        className="relative min-h-0 flex-1 overflow-y-auto [scrollbar-width:thin]"
      >
        <div className="mx-auto flex min-h-full w-full max-w-180 min-w-0 flex-col justify-end px-4 pt-6 pb-5 md:px-6">
          <TalkTimeline
            {...kitProps.talkTimeline}
            className="max-md:[&_[data-slot=copy-button]]:size-11 max-md:[&_[data-slot=more-menu]]:size-11 max-md:[&_[data-slot=text-button]]:min-h-11"
            days={days}
            hasEarlier={talk.onOlder !== undefined}
            onLoadEarlier={talk.onOlder}
            loadingEarlier={talk.loading === "older"}
            copiedId={copied.copied}
            onCopyCode={copied.copy}
            onRetry={mayRetry ? (m) => retry(m.id, m.text) : undefined}
            onCall={canCall ? callThem : undefined}
            callMenu={callMenu}
            renderCall={(item) => {
              const call = calls.get(item.id)
              return call?.media ? (
                <CallBody
                  call={call}
                  name={other}
                  player={playerOf(call.id, call.media.heard)}
                  toText={lines.toText}
                  onAsk={() => ask(call.id)}
                />
              ) : null
            }}
          />
          <LoadMore
            className="max-md:[&_button]:min-h-11"
            label={t("callsp.talk.newer")}
            hasMore={talk.onNewer !== undefined}
            onLoadMore={talk.onNewer}
            loading={talk.loading === "newer"}
          />
          {heldBack && (
            <div
              role="note"
              className="mt-6 flex min-w-0 flex-wrap items-center gap-x-2 gap-y-2 border-t border-border pt-4"
            >
              <p className="min-w-0 flex-1 basis-64 text-sm text-muted-foreground">
                <span className="font-medium text-foreground">{t("callsp.spam.title")}</span>{" "}
                {last?.sms ? t("callsp.spam.text") : t("callsp.spam.textCall")}
              </p>
              {!known && !hidden && !byName && (
                <Soft onClick={() => setAsked({ is: "contact" })}>{t("callsp.talk.addContact")}</Soft>
              )}
              <Button variant="ghost" className={touch} onClick={toNumbers}>
                {t("callsp.foot.blocking")}
              </Button>
            </div>
          )}
          {data.lure && !data.blocked && (
            <div className="pt-6">
              <Phishing onBlock={block} />
            </div>
          )}
        </div>
      </div>
      <div className="mx-auto w-full max-w-180 min-w-0 shrink-0 px-3 pb-3 md:px-6 md:pb-5">
        <Foot
          talk={data}
          line={line}
          lines={lines}
          onUnblock={block}
          onOtherLine={() => onOtherLine(data.peer)}
          onSend={(text) => send(text)}
        />
      </div>
      {asked?.is === "talk" && (
        <DeleteTalkDialog
          name={name}
          hidden={hidden}
          messages={data.messages}
          calls={data.calls}
          onClose={close}
          onDelete={async (what) => {
            const rest = what === "messages" && data.calls > 0
            await conversationsDelete({ id, what })
            close()
            const next = rest ? (lastCall ?? (await findTalk(data.line, data.peer).catch(() => undefined))) : undefined
            onChanged()
            if (next === undefined) onClose()
            else if (next === id) q.reload()
            else navigate(talkPath(next), true)
          }}
        />
      )}
      {asked?.is === "call" && (
        <DeleteCallDialog
          call={asked.call}
          onClose={close}
          onDelete={() => {
            const gone = asked.call.id
            close()
            void attempt(async () => {
              await callsDelete({ id: gone })
              onChanged()
              const left = events.find((e) => e.id !== gone)
              if (data.messages + data.calls <= 1 || !left) onClose()
              else if (id === gone || at === gone) navigate(talkPath(id === gone ? (data.thread ?? left.id) : id), true)
              else q.reload()
            })
          }}
        />
      )}
      {asked?.is === "again" && (
        <TextAgainDialog
          onClose={close}
          onAgain={() => {
            ask(asked.call)
            close()
          }}
        />
      )}
      {asked?.is === "contact" && (
        <AddContactDialog
          number={data.peer}
          onClose={close}
          onSave={async (contact) => {
            await contactsCreate({ name: contact, phones: [{ value: data.peer }] })
            close()
            reload()
          }}
        />
      )}
    </>
  )
  return children(head, data, body)
}

/** A conversation that has nothing in it yet. */
export function FirstMessage({
  talk,
  line,
  paused,
  onSent,
}: {
  talk: Head
  line: NumbersLine | undefined
  paused: boolean
  onSent: (id: string | undefined) => void
}) {
  const name = talkName(talk)
  return (
    <>
      <div className="min-h-0 flex-1 overflow-y-auto">
        <Empty
          className="grid h-full content-center"
          icon={<MessageSquare />}
          title={t("callsp.talk.first.title", { name })}
          description={t("callsp.talk.first.description")}
        />
      </div>
      <div className="mx-auto w-full max-w-180 min-w-0 shrink-0 px-3 pb-3 md:px-6 md:pb-5">
        {!line || !canSms(line) ? (
          <CannotReply title={t("callsp.foot.noSms.title")}>{t("callsp.foot.noSms.text")}</CannotReply>
        ) : paused ? (
          <CannotReply
            title={t("callsp.foot.paused.title")}
            action={<Soft onClick={toNumbers}>{t("callsp.foot.paused.action")}</Soft>}
          >
            {t("callsp.foot.paused.text")}
          </CannotReply>
        ) : (
          <Composer
            key={talk.peer}
            name={name}
            peer={talk.peer}
            line={line}
            focus
            onSend={async (text) => {
              const sent = await sendSms(line.id, talk.peer, text)
              if (!sent.problem) onSent(sent.thread ?? (await findTalk(line.id, talk.peer).catch(() => undefined)))
              return sent.problem
            }}
          />
        )}
      </div>
    </>
  )
}
