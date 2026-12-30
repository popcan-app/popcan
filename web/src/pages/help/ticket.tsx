import { PopcanMark } from "@popcan/brand"
import { Button, Callout, cn, Empty, LoadError, TextButton } from "@popcan/ui"
import { Trash, X } from "lucide-react"
import { useEffect, useRef, useState } from "react"
import {
  ticketsClose,
  ticketsDelete,
  ticketsGet,
  ticketsWrite,
  type TicketConversation,
  type TicketEntry,
  type TicketHelp,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, ErrorLine } from "../../lib/act"
import { announce } from "../../lib/announcer"
import { ConfirmDialog } from "../../lib/confirm-dialog"
import { dateTime } from "../../lib/format"
import { useKeptText } from "../../lib/kept-text"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { HELP_PATH } from "../../shell/help"
import { PageShell } from "../../shell/page-shell"
import { Column, Notices, Safety } from "./bits"
import {
  endText,
  entryWords,
  isEnded,
  stateWord,
  TOPIC_WORDS,
  whyText,
  writePath,
  type Part,
  type Topic,
} from "./model"
import { LetterField, maySend, partText, sendProblem, useOnce } from "./write"

const POLL_MS = 20_000

const back = () => navigate(HELP_PATH)

function aboutLines(help: TicketHelp, about: NonNullable<TicketEntry["about"]>): string[] {
  const parts: Part[] = [
    ...(about.version ? [{ id: "version", on: true, what: { version: about.version } }] : []),
    ...(about.articles ?? []).map((article) => ({ id: article, on: true, what: { article } })),
    ...(about.checks ?? []).map((c) => ({ id: c.id, on: true, what: { check: { ...c, detail: "" } } })),
  ]
  return parts.map((p) => partText(help, p))
}

function Entry({ help, entry, onAgain }: { help: TicketHelp; entry: TicketEntry; onAgain: (text: string) => void }) {
  const own = entry.from === "you"
  const said = own ? entryWords(entry) : undefined
  const bad = entry.status === "refused" || entry.status === "stopped" || entry.status === "unknown"
  const about = entry.about ? aboutLines(help, entry.about) : []
  return (
    <li className={cn("grid min-w-0 gap-1", own ? "justify-items-end" : "justify-items-start")}>
      <p className="flex min-w-0 items-center gap-1.5 px-1 text-xs text-muted-foreground">
        {own ? (
          <span className="sr-only">{t("help.entry.you")}</span>
        ) : (
          <>
            <PopcanMark size={14} decorative />
            <span className="font-medium text-foreground">popcan.app</span>
          </>
        )}
        <time dateTime={new Date(entry.at * 1000).toISOString()}>{dateTime(entry.at)}</time>
      </p>
      <p
        dir="auto"
        className={cn(
          "max-w-[92%] min-w-0 rounded-3xl px-3.5 py-2 text-base leading-snug whitespace-pre-wrap [overflow-wrap:anywhere] md:max-w-[80%]",
          own ? "rounded-ee-sm bg-primary-soft" : "rounded-es-sm bg-surface-2",
        )}
      >
        {entry.text}
      </p>
      {said && (
        <p className={cn("max-w-full px-1 text-xs", bad ? "text-danger" : "text-muted-foreground")}>
          {said}{" "}
          {(entry.status === "refused" || entry.status === "stopped") && (
            <TextButton className="max-md:min-h-11" onClick={() => onAgain(entry.text)}>
              {t("help.entry.again")}
            </TextButton>
          )}
        </p>
      )}
      {about.length > 0 && (
        <details className="max-w-full min-w-0 px-1 text-xs text-muted-foreground">
          <summary className="cursor-pointer max-md:min-h-11 max-md:content-center">{t("help.about.sent")}</summary>
          <ul className="grid min-w-0 gap-0.5 pt-1 [overflow-wrap:anywhere]">
            {about.map((line) => (
              <li key={line} dir="auto">
                {line}
              </li>
            ))}
          </ul>
        </details>
      )}
    </li>
  )
}

function Reply({
  help,
  talk,
  text,
  setText,
  onSent,
}: {
  help: TicketHelp
  talk: TicketConversation
  text: string
  setText: (text: string) => void
  onSent: () => void
}) {
  const [busy, setBusy] = useState(false)
  const [problem, setProblem] = useState<string>()
  const running = useRef(false)
  const once = useOnce()
  const limit = help.limits.text
  const send = async () => {
    if (running.current) return
    running.current = true
    setBusy(true)
    setProblem(undefined)
    try {
      await ticketsWrite({ ticket: talk.ticket }, { text, once: once.word({ text }) })
      once.sent()
      setText("")
    } catch (e) {
      setProblem(sendProblem(e, help))
    } finally {
      running.current = false
      setBusy(false)
      onSent()
    }
  }
  return (
    <form
      className="grid min-w-0 gap-3"
      onSubmit={(e) => {
        e.preventDefault()
        void send()
      }}
    >
      <LetterField
        text={text}
        limit={limit}
        label={t("help.ticket.reply")}
        rows={3}
        disabled={busy}
        onChange={setText}
      />
      <ErrorLine text={problem} />
      <Button
        type="submit"
        variant="primary"
        className="justify-self-start"
        loading={busy}
        disabled={!maySend(text, limit)}
      >
        {t("help.write.send")}
      </Button>
    </form>
  )
}

/** What stands under the messages: how the ticket ended, and the field or the reason why there is none. */
function Foot({
  help,
  talk,
  text,
  setText,
  onSent,
}: {
  help: TicketHelp
  talk: TicketConversation
  text: string
  setText: (text: string) => void
  onSent: () => void
}) {
  const end = endText(talk)
  const until = talk.state === "closed" && talk.mayWrite ? talk.reopenUntil : undefined
  const why = talk.mayWrite || talk.state === "deleted" ? undefined : whyText(talk.why, help)
  const said = [end, until && t("help.end.reopen", { date: dateTime(until) }), why].filter(Boolean).join(" ")
  const fresh = !talk.mayWrite && isEnded(talk) && help.topics.some((o) => o.id === talk.topic && o.mayWrite)
  return (
    <div className="grid min-w-0 gap-4 border-t border-border pt-4">
      {said && <p className="text-sm text-muted-foreground">{said}</p>}
      {talk.mayWrite && <Reply help={help} talk={talk} text={text} setText={setText} onSent={onSent} />}
      {fresh && (
        <Button variant="flat" className="justify-self-start" onClick={() => navigate(writePath(talk.topic))}>
          {t("help.ticket.newTicket")}
        </Button>
      )}
      <Safety />
    </div>
  )
}

/** One ticket. Its messages count as seen once the server has given them out. */
export function TicketView({
  help,
  ticket,
  draft,
  onDraft,
  onChanged,
}: {
  help: TicketHelp
  ticket: string
  /** The text of the draft for a new ticket */
  draft: string
  onDraft: (topic: Topic, text: string) => void
  onChanged: () => void
}) {
  const unread = help.talks.some((o) => o.ticket === ticket && o.unread > 0)
  const q = useQuery(
    `help-ticket-${ticket}`,
    () =>
      ticketsGet({ ticket }).then((talk) => {
        if (unread) onChanged()
        return talk
      }),
    POLL_MS,
  )
  const [text, setText] = useKeptText(`help:${ticket}`)
  const [asked, setAsked] = useState<{ is: "delete" } | { is: "again"; text: string }>()
  const [busy, setBusy] = useState(false)
  const list = useRef<HTMLOListElement>(null)
  const talk = q.data
  const answers = talk?.entries.filter((e) => e.from === "support").length
  const before = useRef<number>(undefined)
  useEffect(() => {
    if (answers === undefined) return
    if (before.current !== undefined && answers > before.current)
      announce(t("help.ticket.new", { count: answers - before.current }))
    before.current = answers
  }, [answers])

  const reload = () => {
    q.reload()
    onChanged()
  }
  const place = (said: string) => {
    if (talk?.mayWrite) setText(said)
    else if (talk) onDraft(talk.topic, said)
    setAsked(undefined)
  }
  const again = (said: string) => {
    const there = (talk?.mayWrite ? text : draft).trim()
    if (there && there !== said.trim()) setAsked({ is: "again", text: said })
    else place(said)
  }
  const remove = async () => {
    setBusy(true)
    const done = await attempt(() => ticketsDelete({ ticket }))
    setBusy(false)
    setAsked(undefined)
    if (!done) return
    setText("")
    onChanged()
    navigate(HELP_PATH, true)
  }

  const erased = talk?.state === "deleted" && talk.closedBy === "you"
  const menu = talk
    ? [
        ...(isEnded(talk) || talk.closing
          ? []
          : [
              {
                id: "close",
                label: t("help.ticket.close"),
                icon: <X aria-hidden />,
                onSelect: () => void attempt(() => ticketsClose({ ticket })).then(reload),
              },
            ]),
        ...(erased
          ? []
          : [
              {
                id: "delete",
                label: t("help.ticket.delete"),
                icon: <Trash aria-hidden />,
                tone: "danger" as const,
                separated: true,
                onSelect: () => setAsked({ is: "delete" }),
              },
            ]),
      ]
    : undefined
  const state = talk && stateWord(talk.state)

  return (
    <PageShell
      section="help"
      pageKey={`help/${ticket}`}
      title={talk ? t(TOPIC_WORDS[talk.topic]) : undefined}
      unnamed={!talk}
      onBack={back}
      backLabel={t("help.ticket.back")}
      status={talk && [talk.number, state].filter(Boolean).join(" · ")}
      menu={menu}
    >
      <Column>
        <Notices help={help} />
        {!talk ? (
          q.error instanceof ApiError && q.error.status === 404 ? (
            <Empty title={t("help.ticket.gone")} action={<Button onClick={back}>{t("help.ticket.back")}</Button>} />
          ) : q.error ? (
            <LoadError {...kitProps.loadError} onRetry={q.reload} />
          ) : (
            <p role="status" className="text-sm text-muted-foreground">
              {t("app.loading")}
            </p>
          )
        ) : (
          <>
            {talk.missing && <Callout tone="neutral" title={t("help.ticket.missing")} />}
            {talk.elsewhere && <Callout tone="neutral" title={t("help.ticket.elsewhere")} />}
            {talk.entries.length > 0 && (
              <ol ref={list} aria-label={t("help.ticket.messages")} className="grid min-w-0 gap-5">
                {talk.entries.map((e) => (
                  <Entry key={e.id} help={help} entry={e} onAgain={again} />
                ))}
              </ol>
            )}
            <Foot help={help} talk={talk} text={text} setText={setText} onSent={reload} />
          </>
        )}
      </Column>
      <ConfirmDialog
        open={asked !== undefined}
        title={t(asked?.is === "again" ? "help.draft.replaceTitle" : "help.delete.question")}
        description={t(asked?.is === "again" ? "help.draft.replaceText" : "help.delete.text")}
        confirmLabel={t(asked?.is === "again" ? "help.draft.replace" : "help.ticket.delete")}
        busy={busy}
        fallback={list}
        onClose={() => setAsked(undefined)}
        onConfirm={() => {
          if (asked?.is === "again") place(asked.text)
          else void remove()
        }}
      />
    </PageShell>
  )
}
