import { ApprovalCard, Button } from "@popcan/ui"
import { useState } from "react"
import { inboxDecide, inboxGet } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"

export function ChatApproval({ item: id, onDone }: { item: string; onDone: () => void }) {
  const q = useQuery(`inbox-item:${id}`, () => inboxGet({ id }))
  const now = useNow(1000)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const item = q.data
  if (!item || item.kind !== "approval" || item.status !== "pending") return null
  const decide = (decision: "allow-once" | "allow-always" | "deny") => {
    setBusy(true)
    setError(undefined)
    inboxDecide({ id }, { decision, nonce: item.nonce ?? "" })
      .then(onDone)
      .catch((e: unknown) => setError(e instanceof Error && e.message ? e.message : t("inbox.error")))
      .finally(() => setBusy(false))
  }
  return (
    <div className="grid gap-2">
      <ApprovalCard
        {...kitProps.approvalCard}
        title={item.title}
        requester={item.sender}
        device={item.device || undefined}
        details={
          item.details ? (
            <pre
              dir="auto"
              className="min-w-0 overflow-x-auto rounded-lg bg-muted px-3 py-2.5 font-mono text-xs leading-relaxed"
            >
              {item.details}
            </pre>
          ) : undefined
        }
        now={now}
        expiresAt={(item.expiresAt ?? 0) * 1000}
        footnote={t("inbox.approval.footnote")}
        disabled={busy}
        onAllow={() => decide("allow-once")}
        onDeny={() => decide("deny")}
      />
      {item.canAlways ? (
        <div>
          <Button size="sm" disabled={busy} onClick={() => decide("allow-always")}>
            {t("inbox.approval.allowAlways")}
          </Button>
        </div>
      ) : null}
      {error ? (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      ) : null}
    </div>
  )
}
