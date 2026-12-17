import { Button, SettingsRow, Switch } from "@popcan/ui"
import { useState } from "react"
import { callsTranscribe, callsTranscript, modelRoles, type TranscriptBrief, type TranscriptPart } from "../api/api.gen"
import { t } from "../i18n"
import { useQuery } from "../lib/use-query"
import { textSwitch, timeMark } from "./calls-model"

const errText = (e: unknown) => (e instanceof Error && e.message ? e.message : t("callsp.error"))

function speaker(side: TranscriptPart["side"], name: string): string {
  if (side === "you") return t("callsp.transcript.you")
  return side === "both" ? t("callsp.transcript.both") : name || t("callsp.transcript.them")
}

function WholeText({ call, name, state }: { call: string; name: string; state: string }) {
  const q = useQuery(`calls:transcript:${call}:${state}`, () => callsTranscript({ id: call }))
  if (q.error && !q.data) return <p className="text-danger">{errText(q.error)}</p>
  return (
    <div className="grid min-w-0 gap-1.5">
      <p className="text-muted-foreground">{t("callsp.transcript.byModel")}</p>
      <ol className="grid max-h-96 min-w-0 gap-1.5 overflow-y-auto">
        {(q.data?.parts ?? []).map((p) => (
          <li key={`${p.side}:${p.from}`} className="grid min-w-0">
            <span className="flex min-w-0 gap-1.5 text-2xs text-muted-foreground">
              <bdi className="min-w-0 truncate">{speaker(p.side, name)}</bdi>
              <span className="tabular-nums">{timeMark(p.from)}</span>
            </span>
            <span dir="auto" className={p.missing ? "text-muted-foreground" : "[overflow-wrap:anywhere]"}>
              {p.missing ? t("callsp.transcript.missing") : p.text}
            </span>
          </li>
        ))}
      </ol>
    </div>
  )
}

export function CallTranscriptView({
  call,
  name,
  brief,
  query,
  allowed,
  onChanged,
}: {
  call: string
  name: string
  brief: TranscriptBrief | undefined
  query: string
  allowed: boolean
  onChanged: () => void
}) {
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const state = brief?.state
  if (!state && !allowed) return null
  const ask = () => {
    if (state === "done" && !window.confirm(t("callsp.transcript.againConfirm"))) return
    setBusy(true)
    setError(undefined)
    callsTranscribe({ id: call })
      .then(onChanged)
      .catch((e: unknown) => setError(errText(e)))
      .finally(() => setBusy(false))
  }
  const askLabel =
    state === "failed" || state === "waiting"
      ? t("callsp.transcript.retry")
      : state
        ? t("callsp.transcript.again")
        : t("callsp.transcript.ask")
  const canAsk = allowed && state !== "writing" && (state !== "waiting" || Boolean(brief?.problem))
  return (
    <section aria-label={t("callsp.transcript.label")} className="grid min-w-0 gap-1 px-1 text-xs leading-normal">
      {state === "done" && open ? <WholeText call={call} name={name} state={state} /> : null}
      {state === "done" && !open ? (
        <p dir="auto" className={query ? "[overflow-wrap:anywhere]" : "line-clamp-3 [overflow-wrap:anywhere]"}>
          {brief?.excerpt}
        </p>
      ) : null}
      {state && state !== "done" ? (
        <p className={state === "failed" ? "text-warn" : "text-muted-foreground"} role="status">
          {t(`callsp.transcript.${state}`)}
          {brief?.problem ? `. ${t(`callsp.transcript.problem.${brief.problem}`)}` : null}
        </p>
      ) : null}
      {error ? (
        <p role="alert" className="text-danger">
          {error}
        </p>
      ) : null}
      <div className="flex min-w-0 flex-wrap gap-1.5">
        {state === "done" ? (
          <Button size="sm" variant="ghost" aria-expanded={open} onClick={() => setOpen(!open)}>
            {open ? t("callsp.transcript.hide") : t("callsp.transcript.show")}
          </Button>
        ) : null}
        {canAsk ? (
          <Button size="sm" variant="ghost" disabled={busy} onClick={ask}>
            {askLabel}
          </Button>
        ) : null}
      </div>
    </section>
  )
}

export function CallsToText({ mode, onChange }: { mode: string | undefined; onChange: (mode: string) => void }) {
  const roles = useQuery("model-roles", () => modelRoles())
  const s = textSwitch(
    mode,
    roles.data?.find((r) => r.role === "stt"),
  )
  const toggle = (on: boolean) => {
    if (on && s.place === "away" && !window.confirm(t("callsp.text.confirm", { address: s.address }))) return
    onChange(on ? s.next : "off")
  }
  const where = s.stopped
    ? t("callsp.text.stopped", { address: s.address })
    : s.place === "unset"
      ? t("callsp.text.unset")
      : t(s.place === "local" ? "callsp.text.local" : "callsp.text.away", { address: s.address })
  return (
    <SettingsRow
      label={t("callsp.text.label")}
      description={
        <span className="grid gap-0.5">
          {s.on ? null : <span>{t("callsp.text.off")}</span>}
          <span className={s.stopped || (s.on && s.place === "unset") ? "text-warn" : undefined}>{where}</span>
          <span>{t("callsp.text.hint")}</span>
        </span>
      }
    >
      <Switch
        aria-label={t("callsp.text.label")}
        checked={s.on}
        disabled={!s.on && s.place === "unset"}
        onCheckedChange={toggle}
      />
    </SettingsRow>
  )
}
