import { Button, Callout, Panel, Switch, Tag } from "@popcan/ui"
import { useState } from "react"
import { agentConnections, usageAdvice, usageGet, usageModels, type ModelRole, type UsageAdvice } from "../api/api.gen"
import { locale, t } from "../i18n"
import { navigate } from "../lib/router"
import { useQuery } from "../lib/use-query"
import {
  adviceFor,
  checkedText,
  connected,
  costText,
  dearChat,
  hintDue,
  hintState,
  keepHint,
  type AdviceFor,
} from "./usage-advice-model"
import { money } from "./usage-model"

const TEXT = {
  quick: "usage.advice.for.quickText",
  everyday: "usage.advice.for.everydayText",
  hard: "usage.advice.for.hardText",
  pictures: "usage.advice.for.picturesText",
  listen: "usage.advice.for.listenText",
  speak: "usage.advice.for.speakText",
} as const satisfies Record<AdviceFor, string>

/** Without advice, or while popcan.app is off, there is nothing to show and nothing went wrong. */
export const useAdvice = () =>
  useQuery("usage-advice", () =>
    usageAdvice({ locale }).then(
      (r) => r.items,
      () => [],
    ),
  )

function Line({ a }: { a: UsageAdvice }) {
  const cost = costText(a)
  return (
    <div className="grid min-w-0 flex-1 basis-60 gap-0.5">
      <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-sm">
        <bdi className="font-medium [overflow-wrap:anywhere]">{a.name ?? a.model}</bdi>
        <Tag tone="agent">{t("usage.advice.recommended")}</Tag>
        {a.level ? <span className="text-muted-foreground">{t(`usage.advice.level.${a.level}`)}</span> : null}
      </span>
      <span className="text-sm text-pretty text-muted-foreground">{a.why}</span>
      <span className={a.old ? "text-xs text-warn" : "text-xs text-muted-foreground"}>
        {cost ? `${cost} ` : ""}
        {checkedText(a)}
      </span>
    </div>
  )
}

/** The models popcan.app advises for a connection, where one of them is chosen. */
export function AdvicePicks({
  provider,
  role,
  model,
  onPick,
}: {
  provider: string | undefined
  role?: ModelRole["role"]
  model: string
  onPick: (model: string) => void
}) {
  const list = adviceFor(useAdvice().data ?? [], provider, role)
  if (list.length === 0) return null
  return (
    <section aria-label={t("usage.advice.title")} className="grid min-w-0 gap-1">
      <ul className="grid min-w-0 divide-y divide-border">
        {list.map((a) => (
          <li key={`${a.for}:${a.model}`} className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2 py-2.5">
            <div className="grid min-w-0 flex-1 basis-60 gap-0.5">
              <span className="text-xs text-muted-foreground">
                {t(`usage.advice.for.${a.for}`)}: {t(TEXT[a.for])}
              </span>
              <Line a={a} />
            </div>
            <Button
              variant="ghost"
              className="bg-hover max-md:min-h-11"
              aria-label={`${t("usage.advice.use")}: ${a.name ?? a.model}`}
              disabled={a.model === model.trim()}
              onClick={() => onPick(a.model)}
            >
              {t("usage.advice.use")}
            </Button>
          </li>
        ))}
      </ul>
      {list.some((a) => a.level) ? (
        <p className="text-xs text-pretty text-muted-foreground">{t("usage.advice.levelNote")}</p>
      ) : null}
    </section>
  )
}

function HintSwitch() {
  const [on, setOn] = useState(() => !hintState().off)
  return (
    <div className="flex min-w-0 items-center gap-4 border-t border-border pt-3">
      <span className="grid min-w-0 flex-1 gap-px">
        <span className="text-sm font-medium">{t("usage.advice.hint.label")}</span>
        <span className="text-xs text-muted-foreground">{t("usage.advice.hint.text")}</span>
      </span>
      <Switch
        aria-label={t("usage.advice.hint.label")}
        checked={on}
        onCheckedChange={(next) => {
          keepHint(next ? 0 : "off")
          setOn(next)
        }}
        className="max-md:before:-inset-3.5"
      />
    </div>
  )
}

/** Which model for what, for the connections the owner has. */
export function AdviceList() {
  const advice = useAdvice().data
  const connections = useQuery("agent-connections", () => agentConnections().catch(() => [])).data
  if (!advice || !connections) return null
  const list = connected(advice, connections)
  return (
    <Panel padding="lg" className="gap-3">
      {list.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t(advice.length === 0 ? "usage.advice.none" : "usage.advice.noneHere")}
        </p>
      ) : (
        <ul className="grid min-w-0 divide-y divide-border">
          {list.map((a) => (
            <li
              key={`${a.connection}:${a.for}:${a.model}`}
              className="grid min-w-0 gap-x-6 gap-y-1 py-3 first:pt-0 last:pb-0 sm:grid-cols-[13rem_minmax(0,1fr)]"
            >
              <div className="grid min-w-0 content-start">
                <span className="text-sm font-medium">{t(`usage.advice.for.${a.for}`)}</span>
                <span className="text-xs text-pretty text-muted-foreground">{t(TEXT[a.for])}</span>
              </div>
              <Line a={a} />
            </li>
          ))}
        </ul>
      )}
      {list.some((a) => a.level) ? (
        <p className="text-xs text-pretty text-muted-foreground">{t("usage.advice.levelNote")}</p>
      ) : null}
      <HintSwitch />
    </Panel>
  )
}

function DearHint({ chat }: { chat: string }) {
  const [closed, setClosed] = useState(false)
  const found = useQuery(`dear-chat:${chat}`, async () => {
    const [{ items: advice }, usage, { items: models }] = await Promise.all([
      usageAdvice({ locale }),
      usageGet({ days: 7 }),
      usageModels(),
    ])
    const dear = dearChat(chat, usage.rows, models, advice)
    if (dear) keepHint(Date.now())
    return dear ?? null
  }).data
  if (closed || !found) return null
  const { model, percent, spent, plan } = found
  return (
    <Callout
      tone="neutral"
      title={t("usage.advice.hint.title", { model })}
      actions={
        <span className="flex flex-wrap gap-2">
          <Button size="sm" className="max-md:min-h-11" onClick={() => navigate("/usage")}>
            {t("usage.advice.hint.more")}
          </Button>
          <Button size="sm" variant="flat" className="max-md:min-h-11" onClick={() => setClosed(true)}>
            {t("usage.advice.hint.close")}
          </Button>
          <Button
            size="sm"
            variant="flat"
            className="max-md:min-h-11"
            onClick={() => {
              keepHint("off")
              setClosed(true)
            }}
          >
            {t("usage.advice.hint.never")}
          </Button>
        </span>
      }
    >
      {t(plan ? "usage.advice.hint.plan" : "usage.advice.hint.paid", { cost: money(spent), model, percent })}
    </Callout>
  )
}

/** At most once a week, under a chat that cost much: which model is enough for short questions. */
export function WeeklyHint({ chat }: { chat: string }) {
  const [due] = useState(() => hintDue(hintState(), Date.now()))
  return due ? <DearHint chat={chat} /> : null
}
