import { ApprovalCard, Button, OptionPrompt, type PromptAnswer } from "@popcan/ui"
import { KeyRound } from "lucide-react"
import { useState } from "react"
import { inboxAnswer, inboxDecide, type InboxItem } from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { useNow } from "../lib/use-now"
import { PatchView } from "./automation"
import { optionLabel } from "./automation-model"
import { ApprovalDetails, FormQuestion } from "./ask-panel"
import { MoreTime } from "./more-time"
import { SignInPanel } from "./sign-in-panel"
import { spokenCode } from "./repair-model"

type Choice = "allow-once" | "allow-always" | "deny"

export function ChatRequest({ item, onDone }: { item: InboxItem; onDone: () => void }) {
  if (item.status === "pending" && item.kind === "signin" && item.signIn)
    return <SignInPanel id={item.signIn} onDone={onDone} />
  return <Decision item={item} onDone={onDone} />
}

function Decision({ item, onDone }: { item: InboxItem; onDone: () => void }) {
  const now = useNow(1000)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  if (item.status !== "pending" || (item.kind !== "approval" && item.kind !== "question")) return null
  const send = (p: Promise<unknown>) => {
    setBusy(true)
    setError(undefined)
    p.then(onDone)
      .catch((e: unknown) => {
        setError(e instanceof Error && e.message ? e.message : t("inbox.error"))
        // Answered somewhere else meanwhile: what is shown here is old.
        if (e instanceof ApiError && (e.status === 409 || e.status === 404)) onDone()
      })
      .finally(() => setBusy(false))
  }
  const decide = (decision: Choice) => send(inboxDecide({ id: item.id }, { decision, nonce: item.nonce ?? "" }))
  const give = (answer: string) => send(inboxAnswer({ id: item.id }, { answer, nonce: item.nonce ?? "" }))
  const answer = (a: PromptAnswer) => give(a.kind === "option" ? a.value : a.text)
  return (
    <div className="grid gap-2">
      {item.kind === "approval" ? (
        <>
          <ApprovalCard
            {...kitProps.approvalCard}
            title={item.title}
            description={item.payment || item.limit ? item.body : undefined}
            requester={item.sender}
            details={item.details || item.payment || item.limit ? <ApprovalDetails item={item} /> : undefined}
            now={now}
            expiresAt={(item.expiresAt ?? 0) * 1000}
            footnote={
              item.voiceCode
                ? `${t("inbox.approval.footnote")} ${t("a11y.voice.confirm.hint", { code: spokenCode(item.voiceCode) })}`
                : t("inbox.approval.footnote")
            }
            disabled={busy}
            onAllow={() => decide("allow-once")}
            onDeny={() => decide("deny")}
          />
          {item.canAlways || item.canExtend ? (
            <div className="flex flex-wrap gap-2">
              {item.canAlways ? (
                <Button size="sm" disabled={busy} onClick={() => decide("allow-always")}>
                  {t("inbox.approval.allowAlways")}
                </Button>
              ) : null}
              <MoreTime item={item} busy={busy} run={send} />
            </div>
          ) : null}
        </>
      ) : (
        <>
          {item.body ? (
            <p dir="auto" className="min-w-0 text-sm leading-relaxed whitespace-pre-line [overflow-wrap:anywhere]">
              {item.body}
            </p>
          ) : null}
          {item.details ? <PatchView patch={item.details} /> : null}
          {item.fields?.length ? (
            <>
              <h3 dir="auto" className="min-w-0 text-sm font-semibold [overflow-wrap:anywhere]">
                {item.title}
              </h3>
              <FormQuestion item={item} busy={busy} onAnswer={give} />
            </>
          ) : (
            <OptionPrompt
              {...kitProps.optionPrompt}
              label={item.title}
              variant="instant"
              allowCustom={item.allowText}
              submitting={busy}
              options={item.options.map((o) => ({ value: o, label: optionLabel(o), icon: <KeyRound aria-hidden /> }))}
              onSubmit={answer}
            />
          )}
          <MoreTime item={item} busy={busy} run={send} block />
        </>
      )}
      {error ? (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      ) : null}
    </div>
  )
}

export function ChatRequests({ items, onDone }: { items: readonly InboxItem[]; onDone: () => void }) {
  if (items.length === 0) return null
  return (
    <section aria-label={t("agentp.chat.waiting")} className="grid max-h-[50vh] min-w-0 gap-3 overflow-y-auto">
      {items.map((item) => (
        <ChatRequest key={item.id} item={item} onDone={onDone} />
      ))}
    </section>
  )
}
