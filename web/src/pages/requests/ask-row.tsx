import { Button, cn, ReplyComposer } from "@popcan/ui"
import { Collapse } from "@popcan/ui/motion"
import { useEffect, useId, useState } from "react"
import { inboxReply, type InboxItem } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { when } from "../../lib/format"
import { navigate } from "../../lib/router"
import { Still } from "../../lib/still"
import { answersAfter, needRows, type Answers, type HomeNeed } from "../home-model"
import { Mark, OutcomeLine } from "./bits"
import { afterReply } from "./inbox-model"
import { amountOf, answersOf, isAsk, isQuoted, kindOf, letterOf, limitLines, rowAnswer, type Outcome } from "./request"
import { LetterView, RequestView } from "./request-card"
import { useRequest } from "./use-request"

export type Settle = (need: HomeNeed, done: string) => void

export interface RowProps<K extends HomeNeed["kind"]> {
  need: Extract<HomeNeed, { kind: K }>
  done: string | undefined
  onDone: Settle
  onChanged: () => void
}

function Reply({ item, onSent }: { item: InboxItem; onSent: () => void }) {
  const [text, setText] = useState("")
  const [busy, setBusy] = useState(false)
  const device = t("shell.section.phone")
  return (
    <div className="grid min-w-0 gap-2">
      {item.body && (
        <p dir="auto" className="min-w-0 text-sm whitespace-pre-line [overflow-wrap:anywhere]">
          {item.body}
        </p>
      )}
      <ReplyComposer
        {...kitProps.replyComposer}
        label={t("inbox.reply.label")}
        placeholder={t("inbox.reply.placeholder", { app: item.sender })}
        note={t(item.deviceOff ? "inbox.reply.offNote" : "inbox.reply.note", { device })}
        sending={busy}
        value={text}
        onValueChange={setText}
        onSend={(said) => {
          setBusy(true)
          void attempt(() => inboxReply({ id: item.id }, { text: said }))
            .then((ok) => {
              if (!ok) return
              setText((typed) => afterReply(typed, said))
              onSent()
            })
            .finally(() => setBusy(false))
        }}
      />
    </div>
  )
}

function RowFacts({ item }: { item: InboxItem }) {
  const letter = letterOf(item)
  if (letter)
    return (
      <div className="grid min-w-0 gap-2 pt-1">
        <p dir="auto" className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">
          {t("requests.letter.line", { to: letter.to, from: letter.from })}
        </p>
        <LetterView letter={letter} compact />
      </div>
    )
  const amount = kindOf(item) === "pay" ? amountOf(item) : undefined
  const lines = [...limitLines(item), item.effect ?? ""].filter(Boolean)
  if (!amount && !item.body && lines.length === 0) return null
  return (
    <div dir="auto" className="grid min-w-0 gap-1 pt-1 text-sm [overflow-wrap:anywhere]">
      {amount && (
        <p>
          <bdi className="font-medium tabular-nums">{amount}</bdi>{" "}
          {t("requests.pay.to", { name: item.payment?.to ?? "" })}
        </p>
      )}
      {item.body && (
        <p className="whitespace-pre-line text-muted-foreground">
          {isQuoted(item) ? `${t("requests.writes", { who: item.sender })}: “${item.body}”` : item.body}
        </p>
      )}
      {lines.map((line) => (
        <p key={line}>{line}</p>
      ))}
    </div>
  )
}

/** What a row says in full, since the short line alone would hide what went wrong. */
const TOLD: ReadonlySet<Outcome> = new Set(["nothing", "failed"])

const soft = "max-md:min-h-11 max-md:px-4 bg-selected not-disabled:not-aria-disabled:hover:bg-selected"

/** One request in a list. It says yes with one tap only to what it shows whole. */
export function AskRow({
  need,
  place,
  done,
  open,
  onOpen,
  onDone,
  onChanged,
  go = navigate,
}: RowProps<"ask"> & {
  place: "home" | "bell"
  open: boolean
  onOpen: (open: boolean) => void
  go?: (path: string) => void
}) {
  const id = useId()
  const request = useRequest(need.item, place, onChanged)
  const { item, settled, busy, problem } = request
  const [under, setUnder] = useState(false)
  const ask = isAsk(item)
  const how = ask ? rowAnswer(item) : item.reply && !item.stale ? "under" : "page"
  const ended = settled !== undefined
  useEffect(() => {
    if (ended && done === undefined) onDone(need, "answered")
  })
  const whole = () => go(`/inbox/${encodeURIComponent(item.id)}`)
  const answeredUnder = () => {
    setUnder(true)
    request.reread()
  }
  const names = answersOf(item)
  const waiting = !ended && done === undefined
  return (
    <li data-slot="request-row" className="grid min-w-0 gap-2.5 border-b border-border py-3 last:border-b-0">
      <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2">
        <div className="flex min-w-0 flex-1 basis-60 items-start gap-3">
          <Mark item={item} />
          <div className="grid min-w-0 flex-1 gap-0.5">
            <p id={`${id}-t`} dir="auto" className="min-w-0 text-sm font-medium [overflow-wrap:anywhere]">
              <button
                type="button"
                onClick={whole}
                className="rounded-sm text-start hover:underline hover:decoration-border hover:underline-offset-4 max-md:min-h-11"
              >
                {item.title}
              </button>
            </p>
            {settled ? (
              <OutcomeLine
                settled={TOLD.has(settled.outcome) ? settled : { ...settled, detail: undefined }}
                focus={request.acted || under}
              />
            ) : !waiting ? (
              <OutcomeLine settled={{ outcome: "answered", text: t("requests.done.replied") }} focus />
            ) : (
              <p dir="auto" className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">
                {[item.sender, when(item.createdAt, request.now)].filter(Boolean).join(", ")}
              </p>
            )}
            {waiting && how === "here" && <RowFacts item={item} />}
            {waiting && problem && how === "here" && <OutcomeLine settled={problem} />}
          </div>
        </div>
        {waiting && (
          <div
            role="group"
            aria-labelledby={`${id}-t`}
            className="ms-auto flex max-w-full flex-wrap items-center gap-1.5"
          >
            {how === "here" && (
              <Still className="flex min-w-0 flex-wrap items-center gap-1.5">
                <Button
                  variant="ghost"
                  className="max-md:min-h-11 max-md:px-4"
                  disabled={busy}
                  onClick={() => request.decide("deny")}
                >
                  {names.no}
                </Button>
                <Button variant="ghost" className={soft} disabled={busy} onClick={() => request.decide("allow-once")}>
                  {names.yes}
                </Button>
              </Still>
            )}
            {how === "under" && (
              <Button
                variant="ghost"
                aria-expanded={open}
                aria-controls={open ? `${id}-a` : undefined}
                className={cn(soft)}
                onClick={() => onOpen(!open)}
              >
                {t(open ? "requests.answer.close" : "requests.answer.open")}
              </Button>
            )}
            {how === "page" && (
              <Button variant="ghost" className={soft} onClick={whole}>
                {t(ask ? "requests.answer.read" : "common.action.open")}
              </Button>
            )}
          </div>
        )}
      </div>
      {how === "under" && (
        <Collapse open={open && waiting}>
          <div id={`${id}-a`} className="min-w-0 pt-1 pb-1 ps-10 max-md:ps-0">
            {ask ? (
              <RequestView item={item} size="inline" place={place} onChanged={answeredUnder} />
            ) : (
              <Reply item={item} onSent={() => onDone(need, "replied")} />
            )}
          </div>
        </Collapse>
      )}
    </li>
  )
}

/** The rows of what waits: what is answered here says how it ended and stays while the list is open. */
export function useNeedRows(needs: readonly HomeNeed[], beyond: number, max?: number) {
  const [answers, setAnswers] = useState<Answers>([])
  const [opened, setOpened] = useState<ReadonlySet<string>>(new Set())
  const kept = answersAfter(answers, needs)
  if (kept !== answers) setAnswers(kept)
  return {
    list: needRows(needs, kept, beyond, opened, max),
    opened,
    onOpen: (id: string, open: boolean) =>
      setOpened((all) => {
        const next = new Set(all)
        if (open) next.add(id)
        else next.delete(id)
        return next
      }),
    onDone: (need: HomeNeed, done: string) =>
      setAnswers((all) => [...all.filter((a) => a.need.id !== need.id), { need, done, gone: false }]),
  }
}
