import { AnsweredBanner } from "@popcan/ui"
import { inboxGet, type InboxItem } from "../../api/api.gen"
import { AnswerRows, AskForm, AskOutcome, PaymentRows } from "../../cards/ask-form"
import { AskHead } from "../../cards/ask"
import { answerText, inboxItemOf, type AskCardData, type AskStatus } from "../../cards/ask-model"
import { t } from "../../i18n"
import { useQuery } from "../../lib/use-query"
import { LimitNote } from "../settings/send-limits"

/** What an approval would do: the payment first, then what it was called with. */
export function ApprovalDetails({ item }: { item: Pick<InboxItem, "payment" | "details" | "limit"> }) {
  return (
    <div className="grid min-w-0 gap-2.5">
      {item.limit && <LimitNote limit={item.limit} />}
      {item.payment && <PaymentRows payment={item.payment} />}
      {item.details && (
        <pre
          dir="auto"
          className="min-w-0 overflow-x-auto rounded-lg bg-muted px-3 py-2.5 font-mono text-xs leading-relaxed"
        >
          {item.details}
        </pre>
      )}
    </div>
  )
}

export function FormQuestion({
  item,
  busy,
  onAnswer,
}: {
  item: Pick<InboxItem, "title" | "fields">
  busy: boolean
  onAnswer: (answer: string) => void
}) {
  const fields = item.fields ?? []
  return (
    <AskForm
      label={item.title}
      fields={fields}
      busy={busy}
      onSubmit={(values) => onAnswer(answerText({ fields }, values))}
    />
  )
}

export function FormAnswer({ item }: { item: Pick<InboxItem, "fields" | "answer"> }) {
  return (
    <div className="grid min-w-0 gap-2.5">
      <AnsweredBanner outcome="answered" who={t("inbox.answered.who")} verb={t("inbox.answered.verb")} />
      <AnswerRows fields={item.fields ?? []} answer={item.answer ?? ""} />
    </div>
  )
}

/** The same request in the chat's history: what was asked and how it ended. The answer itself is given under the chat. */
export function AskState({ asked }: { asked: AskCardData }) {
  const id = inboxItemOf(asked.link)
  return id ? <LiveAskState asked={asked} id={id} /> : <AskStateView asked={asked} status={asked.status} />
}

function LiveAskState({ asked, id }: { asked: AskCardData; id: string }) {
  const { data } = useQuery(`ask:${id}`, () => inboxGet({ id }), 5000)
  return <AskStateView asked={asked} status={data && data.status !== "open" ? data.status : asked.status} />
}

function AskStateView({ asked, status }: { asked: AskCardData; status: AskStatus }) {
  return (
    <div className="grid min-w-0 gap-3 p-3">
      <AskHead asked={asked} />
      {status === "pending" ? (
        <p className="text-sm text-muted-foreground">{t("cards.ask.below")}</p>
      ) : (
        <AskOutcome status={status} />
      )}
    </div>
  )
}
