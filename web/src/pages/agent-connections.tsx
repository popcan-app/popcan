import { BackendCard, Button, Dialog, DialogContent, Field, InlineConfirm, Input } from "@popcan/ui"
import { Bot, Plus } from "lucide-react"
import { useState } from "react"
import {
  agentConnectionCreate,
  agentConnectionDefault,
  agentConnectionDelete,
  agentConnectionTest,
  type AgentStatus,
  type ModelConnection,
} from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { when } from "../lib/format"
import { useNow } from "../lib/use-now"
import type { Query } from "../lib/use-query"
import { connStatus, draftProblem, emptyDraft, type ConnectionDraft } from "./agent-model"

const errText = (err: unknown) => (err instanceof Error && err.message ? err.message : t("app.error"))

function ConnectDialog({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const [draft, setDraft] = useState<ConnectionDraft>(emptyDraft)
  const [touched, setTouched] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const problem = draftProblem(draft)
  const bad = (field: typeof problem) =>
    touched && field && problem === field ? t(`agentp.conn.bad.${field}`) : undefined
  const set = (key: keyof ConnectionDraft) => (e: { target: { value: string } }) =>
    setDraft({ ...draft, [key]: e.target.value })
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("agentp.conn.new")}
        description={t("agentp.conn.newDescription")}
      >
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            setTouched(true)
            if (problem) return
            setBusy(true)
            setError(undefined)
            agentConnectionCreate({
              provider: "anthropic",
              name: draft.name.trim(),
              model: draft.model.trim(),
              apiKey: draft.apiKey.trim(),
              baseUrl: draft.baseUrl.trim(),
            })
              .then(onDone)
              .catch((err: unknown) => {
                setError(errText(err))
                setBusy(false)
              })
          }}
        >
          <Field label={t("agentp.conn.name")} error={bad("name")}>
            <Input value={draft.name} onChange={set("name")} maxLength={60} dir="auto" />
          </Field>
          <Field label={t("agentp.conn.model")} description={t("agentp.conn.modelHint")} error={bad("model")}>
            <Input value={draft.model} onChange={set("model")} maxLength={128} autoComplete="off" />
          </Field>
          <Field label={t("agentp.conn.key")} description={t("agentp.conn.keyHint")} error={bad("key")}>
            <Input
              type="password"
              value={draft.apiKey}
              onChange={set("apiKey")}
              maxLength={4096}
              autoComplete="new-password"
            />
          </Field>
          <Field label={t("agentp.conn.baseUrl")} description={t("agentp.conn.baseUrlHint")} error={bad("baseUrl")}>
            <Input value={draft.baseUrl} onChange={set("baseUrl")} maxLength={512} autoComplete="off" />
          </Field>
          {error ? (
            <p role="alert" className="text-sm text-danger">
              {error}
            </p>
          ) : null}
          <Button type="submit" variant="primary" disabled={busy}>
            {t("agentp.conn.connect")}
          </Button>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export function Connections({
  list,
  status,
  onChanged,
}: {
  list: Query<ModelConnection[]>
  status: AgentStatus | undefined
  onChanged: () => void
}) {
  const now = useNow(60_000)
  const [adding, setAdding] = useState(false)
  const [busy, setBusy] = useState<string>()
  const [error, setError] = useState<string>()
  const act = (id: string, p: Promise<unknown>) => {
    setBusy(id)
    setError(undefined)
    p.catch((err: unknown) => setError(errText(err))).finally(() => {
      setBusy(undefined)
      onChanged()
    })
  }
  const budget = status?.dailyBudget ?? 0
  const note = (c: ModelConnection) => {
    if (!c.testedAt) return undefined
    const time = when(c.testedAt, now)
    return c.testOk
      ? t("agentp.conn.testOk", { time })
      : t("agentp.conn.testFailed", { time, error: c.testError ?? "" })
  }
  return (
    <>
      {error ? (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      ) : null}
      <div className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(min(100%,16.25rem),1fr))] gap-2.5">
        {(list.data ?? []).map((c) => (
          <BackendCard
            {...kitProps.backendCard}
            key={c.id}
            name={c.name}
            via={c.baseUrl ? t("agentp.conn.viaServer", { url: c.baseUrl }) : t("agent.backend.via.apiKey")}
            status={connStatus(c)}
            icon={<Bot />}
            isDefault={c.default}
            model={c.model}
            usage={
              c.default && budget > 0
                ? {
                    value: status?.tokensToday ?? 0,
                    max: budget,
                    label: t("agentp.tokensToday"),
                    valueText: `${(status?.tokensToday ?? 0).toLocaleString()} / ${budget.toLocaleString()}`,
                  }
                : undefined
            }
            note={note(c)}
            actions={
              <>
                <Button size="sm" disabled={busy === c.id} onClick={() => act(c.id, agentConnectionTest({ id: c.id }))}>
                  {t("agent.backend.test")}
                </Button>
                {c.default ? null : (
                  <Button
                    size="sm"
                    variant="ghost"
                    disabled={busy === c.id}
                    onClick={() => act(c.id, agentConnectionDefault({ id: c.id }))}
                  >
                    {t("agent.backend.makeDefault")}
                  </Button>
                )}
                <span className="flex-1" />
                <InlineConfirm
                  {...kitProps.inlineConfirm}
                  label={t("agent.backend.disconnect")}
                  question={t("agentp.conn.disconnectQuestion", { name: c.name })}
                  confirmLabel={t("agent.backend.disconnect")}
                  disabled={busy === c.id}
                  onConfirm={() => act(c.id, agentConnectionDelete({ id: c.id }))}
                />
              </>
            }
          />
        ))}
        <BackendCard
          {...kitProps.backendCard}
          name={t("agentp.provider.anthropic")}
          via={t("agent.backend.via.apiKey")}
          status="off"
          icon={<Bot />}
          note={t("agentp.conn.addNote")}
          actions={
            <Button size="sm" onClick={() => setAdding(true)}>
              <Plus aria-hidden />
              {t("agent.backend.setUp")}
            </Button>
          }
        />
      </div>
      {adding ? (
        <ConnectDialog
          onClose={() => setAdding(false)}
          onDone={() => {
            setAdding(false)
            onChanged()
          }}
        />
      ) : null}
    </>
  )
}
