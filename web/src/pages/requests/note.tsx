import { Callout, cn, MessageThread, ReplyComposer, TextButton, type ThreadMessage } from "@popcan/ui"
import { ArrowRight } from "lucide-react"
import { useState } from "react"
import {
  deviceFault,
  deviceGet,
  deviceRestart,
  deviceStart,
  inboxAction,
  inboxOpen,
  inboxReply,
  type Device,
  type InboxItem,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { errorText } from "../../lib/act"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { chatPath } from "../addresses"
import { talkPath } from "../help/model"
import { appPath, faultText, senderApp } from "../apps-model"
import { phonePath } from "../phone-view"
import { sharedPath } from "../pages/shared-model"
import { skillPath } from "../skills-model"
import { taskPath } from "../tasks-model"
import { Press, Words } from "./bits"
import { afterReply, deviceFailure } from "./inbox-model"
import { Head } from "./shell"

const soft = "bg-selected not-disabled:not-aria-disabled:hover:bg-selected"

const threadOf = (item: InboxItem): ThreadMessage[] =>
  item.thread.map((m, index) => ({
    id: `m${index}`,
    direction: m.out ? "out" : "in",
    sender: m.out ? t("inbox.thread.sentBy") : m.sender,
    text: m.text,
  }))

const REPLY_NOTES = {
  on: "requests.note.reply",
  off: "requests.note.off",
  starting: "requests.note.startingReply",
  failed: "requests.note.failedReply",
  silent: undefined,
} as const

const LOOK_MS = 15_000
const START_MS = 2_000

export type Power = "on" | "off" | "starting" | "failed" | "silent"

export function powerOf(d: Pick<Device, "state" | "desired" | "connected" | "booting" | "gaveUp">): Power {
  if (d.gaveUp) return "failed"
  if (d.state === "running") return d.connected ? "on" : d.booting ? "starting" : "silent"
  if (d.desired === "stopped") return "off"
  return d.state === "failed" || d.state === "missing" ? "failed" : "starting"
}

/** The phone as this page needs it: what the server says now, not what held when the notification was read. */
function usePower(phone: boolean, wasOff: boolean) {
  const [asked, setAsked] = useState<number>()
  const [refused, setRefused] = useState<string>()
  const [sending, setSending] = useState(false)
  const [fast, setFast] = useState(false)
  const device = useQuery(
    `note-device:${phone}`,
    () => (phone ? deviceGet() : Promise.resolve(undefined)),
    phone ? (fast ? START_MS : LOOK_MS) : 0,
  )
  const known = asked === undefined || (device.updated ?? 0) > asked ? device.data : undefined
  const told = known ? powerOf(known) : !wasOff ? "on" : asked !== undefined ? "starting" : "off"
  const power: Power = sending ? "starting" : refused !== undefined && told !== "on" ? "failed" : told
  if (fast !== (power === "starting")) setFast(power === "starting")
  const failed = power === "failed"
  const fault = useQuery(`note-fault:${failed}`, () => (failed ? deviceFault() : Promise.resolve(undefined))).data
  const start = () => {
    setSending(true)
    setRefused(undefined)
    void (device.data?.state === "failed" ? deviceRestart() : deviceStart())
      .catch((e: unknown) => setRefused(errorText(e)))
      .finally(() => {
        setAsked(Date.now())
        setSending(false)
        device.reload()
      })
  }
  return { power, start, why: failed ? (faultText(fault) ?? refused) : undefined, gaveUp: known?.gaveUp === true }
}

/** A message that asks nothing: a notification of the phone or a word of an agent or of Popcan. */
export function NoteView({ item, now, onChanged }: { item: InboxItem; now: number; onChanged: () => void }) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const [sent, setSent] = useState<string>()
  const [reply, setReply] = useState("")
  const phone = item.kind === "notification"
  const { power, start, why, gaveUp } = usePower(phone, item.deviceOff === true)
  const down = phone && power !== "on"
  const run = (work: () => Promise<unknown>) => {
    setBusy(true)
    setError(undefined)
    setSent(undefined)
    void work()
      .catch((e: unknown) => {
        const failure = deviceFailure(item.kind, e)
        if (failure === "gone") return
        setError(failure ? t("inbox.action.unavailable", { device: t("shell.section.phone") }) : errorText(e))
      })
      .finally(() => {
        setBusy(false)
        onChanged()
      })
  }
  const app = senderApp(item.senderKey)
  const shared = item.source === "system" && /^shared-page:(.+)$/.exec(item.senderKey)?.[1]
  const talk = item.conversation ?? item.result?.thread
  const links = [
    item.ticket && { label: t("requests.note.ticket"), path: talkPath(item.ticket) },
    shared && { label: t("requests.note.sharedPage"), path: `${sharedPath(shared)}/review` },
    item.taskId && { label: t("inbox.openTask"), path: taskPath(item.taskId) },
    item.chat && { label: t("inbox.openChat"), path: chatPath(item.chat) },
    item.skill && { label: t("inbox.openSkill"), path: skillPath(item.skill) },
    talk && { label: t("requests.done.openTalk"), path: `/calls/talk/${encodeURIComponent(talk)}` },
  ].filter((l): l is { label: string; path: string } => Boolean(l))
  const actions = phone && item.stale ? [] : item.actions
  return (
    <div className="grid min-w-0 gap-6">
      <Head
        item={{ ...item, chat: undefined, skill: undefined, taskId: undefined }}
        title={item.title}
        who={item.sender}
        size="page"
        now={now}
      />
      {item.reply ? (
        <MessageThread
          {...kitProps.messageThread}
          label={t("inbox.thread.label", { app: item.sender })}
          messages={threadOf(item)}
        />
      ) : (
        item.body && (
          <p
            dir="auto"
            className="max-w-140 min-w-0 text-base leading-relaxed whitespace-pre-line [overflow-wrap:anywhere]"
          >
            {item.body}
          </p>
        )
      )}
      {item.quote && (
        <Words by={item.quote.by || item.sender} big>
          {item.quote.text}
        </Words>
      )}
      {item.reply && !item.stale && (
        <ReplyComposer
          {...kitProps.replyComposer}
          label={t("inbox.reply.label")}
          placeholder={t("inbox.reply.placeholder", { app: item.sender })}
          note={REPLY_NOTES[power] && t(REPLY_NOTES[power])}
          disabled={down}
          sending={busy}
          value={reply}
          onValueChange={setReply}
          onSend={(text) =>
            run(() => inboxReply({ id: item.id }, { text }).then(() => setReply((typed) => afterReply(typed, text))))
          }
        />
      )}
      {phone && item.stale && <p className="text-sm text-muted-foreground">{t("requests.note.gone")}</p>}
      {phone && power === "failed" && (
        <Callout tone="danger" role="alert" title={t(gaveUp ? "apps.phone.gaveUp" : "apps.phone.failed")}>
          {why ?? t("apps.phone.failedText")}{" "}
          <TextButton onClick={() => navigate(phonePath())}>{t("a11y.alerts.open")}</TextButton>
        </Callout>
      )}
      {phone && power === "silent" && (
        <Callout tone="neutral" role="status" title={t("apps.phone.silent")}>
          {t("apps.phone.silentText")}{" "}
          <TextButton onClick={() => navigate(phonePath())}>{t("a11y.alerts.open")}</TextButton>
        </Callout>
      )}
      {(phone || actions.length > 0 || links.length > 0) && (
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          {phone && (power === "off" || power === "failed") && (
            <Press variant="neutral" disabled={busy} onClick={start}>
              {t(power === "failed" ? "apps.phone.start" : "requests.note.turnOn")}
            </Press>
          )}
          {phone && power === "starting" && (
            <p role="status" className="text-sm text-muted-foreground">
              {t("requests.note.starting")}
            </p>
          )}
          {actions.map((a) => (
            <Press
              key={a}
              variant="ghost"
              className={soft}
              disabled={busy || down}
              onClick={() => run(() => inboxAction({ id: item.id }, { action: a }).then(() => setSent(a)))}
            >
              <span dir="auto" className="min-w-0 truncate">
                {a}
              </span>
            </Press>
          ))}
          {phone && power !== "starting" && (
            <Press
              variant="ghost"
              className={cn(actions.length === 0 && soft)}
              disabled={busy}
              onClick={() => run(() => inboxOpen({ id: item.id }).then(() => navigate(app ? appPath(app) : "/phone")))}
            >
              {t(item.stale ? "inbox.open.app" : "inbox.open.notification")}
            </Press>
          )}
          {links.map((l) => (
            <Press key={l.path} variant="ghost" className={soft} onClick={() => navigate(l.path)}>
              {l.label}
              <ArrowRight aria-hidden className="rtl:-scale-x-100" />
            </Press>
          ))}
        </div>
      )}
      {sent && (
        <p role="status" dir="auto" className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">
          {t("requests.note.sent", { action: sent })}
        </p>
      )}
      {error && (
        <p role="alert" dir="auto" className="min-w-0 text-sm text-danger [overflow-wrap:anywhere]">
          {error}
        </p>
      )}
    </div>
  )
}
