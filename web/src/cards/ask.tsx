import { Button } from "@popcan/ui"
import { useMemo, useState } from "react"
import { t } from "../i18n"
import { Still } from "../lib/still"
import { useNow } from "../lib/use-now"
import { AskForm, AskOutcome, PaymentRows } from "./ask-form"
import { answerText, askCode, formOf, readAsk, type AskCardData, type AskStatus } from "./ask-model"
import type { CardProps } from "./card-props"
import { Unreadable } from "./unreadable"

const MAX_REASON = 300
const ANSWER = "ask_answer"

/** Who asks and their own words, quoted so they do not pass for Popcan's. */
export function AskHead({ asked }: { asked: Pick<AskCardData, "kind" | "title" | "who" | "text" | "payment"> }) {
  const who = asked.who || t("cards.ask.someone")
  return (
    <div className="grid min-w-0 gap-2">
      <figure className="grid min-w-0 gap-0.5">
        <figcaption className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
          <bdi>{asked.kind === "question" ? t("cards.ask.asks", { who }) : t("cards.ask.confirms", { who })}</bdi>
        </figcaption>
        <blockquote className="grid min-w-0 gap-1 border-s-2 border-border ps-2.5">
          <h3 dir="auto" className="min-w-0 text-base font-semibold [overflow-wrap:anywhere]">
            {asked.title}
          </h3>
          {asked.text && (
            <p dir="auto" className="min-w-0 text-sm whitespace-pre-line [overflow-wrap:anywhere]">
              {asked.text}
            </p>
          )}
        </blockquote>
      </figure>
      {asked.payment && <PaymentRows payment={asked.payment} />}
    </div>
  )
}

function PanelLink({ link, open }: { link: string; open?: (url: string) => void }) {
  if (!link) return null
  return (
    <div className="grid min-w-0 gap-1.5">
      <p className="text-sm">{t("cards.ask.linkOnly")}</p>
      {open && (
        <div>
          <Button variant="primary" onClick={() => open(link)}>
            {t("cards.ask.open")}
          </Button>
        </div>
      )}
      <a
        href={link}
        target="_blank"
        rel="noopener noreferrer"
        className="min-w-0 font-mono text-xs underline [overflow-wrap:anywhere]"
      >
        {link}
      </a>
    </div>
  )
}

interface AskProps extends Pick<CardProps, "call" | "note" | "open"> {
  data: AskCardData
  code: string
}

function Ask({ data, code, call, note, open }: AskProps) {
  const now = useNow(1000)
  const [answered, setAnswered] = useState<AskStatus>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const late = data.expiresAt > 0 && data.expiresAt * 1000 <= now
  const status = answered ?? (data.status === "pending" && late ? "expired" : data.status)

  const send = (args: Record<string, unknown>, done: AskStatus, told: string) => {
    if (!call || busy) return
    setBusy(true)
    setError(undefined)
    call(ANSWER, { id: data.id, code, ...args })
      .then(() => {
        setAnswered(done)
        note?.(told)
      })
      .catch((err: unknown) => {
        const reason = err instanceof Error ? err.message : String(err)
        setError(t("cards.ask.failed", { reason: reason.slice(0, MAX_REASON) }))
      })
      .finally(() => setBusy(false))
  }

  // A code is good for one try, so after a refusal only the panel is left.
  const answers = call && code && !error
  return (
    <section className="grid min-w-0 gap-3 p-3" aria-label={data.title}>
      <AskHead asked={data} />
      {error && status === "pending" && (
        <p role="alert" dir="auto" className="min-w-0 text-sm text-danger [overflow-wrap:anywhere]">
          {error}
        </p>
      )}
      {status !== "pending" ? (
        <AskOutcome status={status} />
      ) : !answers ? (
        <PanelLink link={data.link} open={open} />
      ) : data.kind === "question" ? (
        <Still>
          <AskForm
            label={data.title}
            fields={formOf(data)}
            busy={busy}
            onSubmit={(values) =>
              send(
                { answer: answerText(data, values) },
                "answered",
                "The owner answered the card. Call ask_owner with the id, or runs_wait with the run, to go on.",
              )
            }
          />
        </Still>
      ) : (
        <Still className="flex min-w-0 flex-wrap gap-2">
          <Button
            variant="primary"
            loading={busy}
            onClick={() => send({}, "allowed", "The owner allowed it. Call runs_wait with the run.")}
          >
            {data.kind === "pay" ? t("cards.ask.pay.submit") : t("cards.ask.allow")}
          </Button>
          <Button disabled={busy} onClick={() => send({ deny: true }, "denied", "The owner did not allow it.")}>
            {data.kind === "pay" ? t("cards.ask.pay.deny") : t("cards.ask.deny")}
          </Button>
        </Still>
      )}
    </section>
  )
}

/** A question, a confirmation or a payment in a client. Without a one-time code it only shows the way to the panel. */
export function AskCard({ data, meta, call, note, open }: CardProps) {
  const read = useMemo(() => readAsk(data), [data])
  if (!read) return <Unreadable />
  return <Ask data={read} code={askCode(meta)} call={call} note={note} open={open} />
}
