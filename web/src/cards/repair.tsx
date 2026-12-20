import { KeyValueList, KeyValueRow, Tag } from "@popcan/ui"
import { useEffect, useEffectEvent, useMemo, useState } from "react"
import { t } from "../i18n"
import { AsOf, CardLink } from "./card-link"
import type { CardProps } from "./card-props"
import { nextRead, readRepair, repairTone, REPAIR_READ, type RepairView } from "./repair-model"
import { Unreadable } from "./unreadable"

const TRIES = 3

function useLatest(first: RepairView | undefined, call: CardProps["call"]): RepairView | undefined {
  const [latest, setLatest] = useState<RepairView>()
  const read = useEffectEvent(async () => (call ? readRepair((await call(REPAIR_READ, {})).data) : undefined))
  const id = first?.id
  const canCall = call !== undefined
  useEffect(() => {
    if (!id || !canCall) return undefined
    const started = Date.now()
    let failed = 0
    let timer: ReturnType<typeof setTimeout> | undefined
    let closed = false
    const check = () => {
      timer = undefined
      if (document.hidden) {
        timer = setTimeout(check, 1000)
        return
      }
      read().then(
        (v) => {
          if (closed) return
          if (v?.id === id) {
            failed = 0
            setLatest(v)
          } else failed += 1
          const ms = v ? nextRead(v.status, Date.now() - started) : failed < TRIES ? 15_000 : undefined
          if (ms !== undefined && failed < TRIES) timer = setTimeout(check, ms)
        },
        () => {
          failed += 1
          if (!closed && failed < TRIES) timer = setTimeout(check, 15_000)
        },
      )
    }
    check()
    return () => {
      closed = true
      clearTimeout(timer)
    }
  }, [id, canCall])
  return latest?.id === id ? latest : first
}

/** A repair's verdict next to the server's own status; whether it worked is never the agent's word. */
export function RepairCard({ data, call, open, panel }: CardProps) {
  const first = useMemo(() => readRepair(data), [data])
  const view = useLatest(first, call)
  if (!view) return <Unreadable />
  const v = view.verdict
  return (
    <section className="grid min-w-0 gap-3 p-3" aria-label={t("cards.repair.title", { ref: view.ref })}>
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <h3 dir="ltr" className="min-w-0 flex-1 font-mono text-sm font-semibold [overflow-wrap:anywhere]">
          {view.ref}
        </h3>
        <Tag tone={repairTone(view)}>{t("cards.repair.status", { status: view.status })}</Tag>
      </div>
      {view.regressedAt > 0 && (
        <p role="status" className="text-sm text-danger">
          {t("cards.repair.regressed")}
        </p>
      )}
      {v && (
        <div className="grid min-w-0 gap-1.5">
          <p className="text-sm font-medium">
            {t("cards.repair.verdict", { verdict: v.verdict === "needs-owner" ? "owner" : v.verdict })}
          </p>
          <KeyValueList>
            <KeyValueRow label={t("cards.repair.cause")} value={<bdi>{v.cause}</bdi>} />
            {v.evidence && <KeyValueRow label={t("cards.repair.evidence")} value={<bdi>{v.evidence}</bdi>} />}
            {v.tried && <KeyValueRow label={t("cards.repair.tried")} value={<bdi>{v.tried}</bdi>} />}
            {v.next && <KeyValueRow label={t("cards.repair.next")} value={<bdi>{v.next}</bdi>} />}
          </KeyValueList>
        </div>
      )}
      <p className="text-xs text-muted-foreground">{t("cards.repair.decides")}</p>
      <CardLink link={view.link} open={open} panel={panel}>
        {t("cards.repair.open")}
      </CardLink>
      <AsOf at={view.readAt} />
    </section>
  )
}
