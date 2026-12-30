import { cn, Field, Input, SegmentedControl, SegmentedControlItem } from "@popcan/ui"
import { Check, TriangleAlert } from "lucide-react"
import type { PhoneDownload, SetupPhone } from "../../api/api.gen"
import { ServerCommand } from "../../auth/frame"
import { t, type MessageKey } from "../../i18n"
import { clock } from "../../lib/format"
import { faultText } from "../apps-model"
import { rulesRead } from "./draft"
import {
  downloaded,
  downloadSize,
  HOST_COMMAND,
  isStuck,
  providerName,
  PROVIDERS,
  type AgentDraft,
  type PhoneView,
  type ProviderId,
} from "./model"
import { Answer, field, Group, input, Note, Read, Rows, SwitchLine } from "./parts"
import type { StepProps } from "./steps-start"

const WORDS: Readonly<Record<PhoneView, readonly [title: MessageKey, text: MessageKey]>> = {
  off: ["setup.power.offTitle", "setup.power.offText"],
  on: ["setup.power.onTitle", "setup.power.onText"],
  getting: ["setup.power.title", "setup.power.text"],
  slow: ["setup.power.slowTitle", "setup.power.slowText"],
  unpacking: ["setup.power.title", "setup.power.unpackText"],
  starting: ["setup.power.title", "setup.power.startText"],
  waking: ["setup.power.title", "setup.power.startText"],
  failed: ["setup.power.failedTitle", "setup.power.failedText"],
  space: ["setup.power.spaceTitle", "setup.power.spaceText"],
  host: ["setup.power.hostTitle", "setup.power.hostText"],
  fault: ["setup.power.faultTitle", "setup.todo.phoneFault"],
}

export function powerWords(view: PhoneView, phone: SetupPhone | undefined): readonly [title: string, text: string] {
  if (view === "off" && phone?.download) return [t("setup.power.offTitle"), t(aheadText(phone.download))]
  const [title, text] = WORDS[view]
  if (view !== "fault") return [t(title), t(text)]
  return [
    t(title),
    (phone?.code === "refused" || phone?.code === "exited" ? undefined : faultText(faultOf(phone))) ??
      t("setup.todo.phoneFault"),
  ]
}

function aheadText(d: PhoneDownload): MessageKey {
  if (d.state !== "failed") return "setup.power.aheadText"
  if (d.code === "signature") return "setup.power.signatureText"
  return d.code === "space" ? "setup.power.spaceText" : "setup.power.failedText"
}

const faultOf = (phone: SetupPhone | undefined) => ({ code: phone?.code }) as Parameters<typeof faultText>[0]

const STAGES = ["getting", "starting", "waking", "ready"] as const

function stageOf(view: PhoneView): number {
  if (view === "on") return 3
  if (view === "waking") return 2
  return view === "starting" || view === "fault" ? 1 : 0
}

export function Power({ view, phone }: { view: PhoneView; phone: SetupPhone | undefined }) {
  const download = phone?.download
  if (view === "off" && !download) return null
  if (view === "host") return <ServerCommand>{HOST_COMMAND}</ServerCommand>
  const at = stageOf(view)
  const off = view === "off"
  const stuck = isStuck(view) || (off && download?.state === "failed")
  const on = view === "on"
  const percent = at > 0 ? 100 : downloaded(download)
  const known = at > 0 || download?.total !== undefined
  const tried = download?.failedAt
  return (
    <>
      {at === 0 && !download ? null : (
        <div className="grid gap-2">
          <div
            role="progressbar"
            aria-label={t("setup.power.bar")}
            aria-valuenow={known ? percent : undefined}
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuetext={
              known ? t(stuck && at === 0 ? "setup.power.stopped" : "setup.power.percent", { percent }) : undefined
            }
            className="h-2 overflow-hidden rounded-full bg-surface-2"
          >
            <div
              className={cn(
                "h-full rounded-full transition-[width] duration-500 motion-reduce:transition-none",
                stuck && at === 0 ? "bg-muted-foreground" : "bg-ok",
              )}
              style={{ width: `${percent}%` }}
            />
          </div>
          <p className="text-base text-muted-foreground tabular-nums">
            {at > 0 || !download ? t("setup.power.here") : downloadSize(download)}
            {download?.unpacking ? `. ${t("setup.power.unpacking")}` : ""}
            {stuck && tried ? `. ${t("setup.power.last", { time: clock(tried) })}` : ""}
          </p>
        </div>
      )}
      {off ? null : (
        <ol className="grid">
          {STAGES.map((name, i) => {
            const done = i < at || on
            const now = i === at && !on
            return (
              <li
                key={name}
                aria-current={now ? "step" : undefined}
                className={cn(
                  "flex min-h-12 items-center gap-4 text-md",
                  now ? "font-medium" : !done && "text-muted-foreground",
                )}
              >
                <span
                  aria-hidden
                  className={cn(
                    "grid size-6 shrink-0 place-items-center rounded-full",
                    done
                      ? "bg-ok text-background"
                      : now
                        ? stuck
                          ? "text-danger"
                          : "inset-ring-[6px] inset-ring-ok"
                        : "inset-ring inset-ring-control",
                  )}
                >
                  {done ? (
                    <Check className="size-4" strokeWidth={3} />
                  ) : now && stuck ? (
                    <TriangleAlert className="size-5" />
                  ) : null}
                </span>
                {t(`setup.power.stage.${name}`)}
                {now && stuck ? <span className="font-normal text-danger">{t("setup.power.halt")}</span> : null}
              </li>
            )
          })}
        </ol>
      )}
    </>
  )
}

export interface AgentProblem {
  field: "key" | "model"
  text: string
}

const hinted = (label: string, hint: string) => (
  <>
    {label} <span className="font-normal text-muted-foreground">{hint}</span>
  </>
)

function Provider({
  a,
  change,
  problem,
  saved,
}: {
  a: AgentDraft
  change: (next: Partial<AgentDraft>) => void
  problem?: AgentProblem
  saved: boolean
}) {
  const own = a.provider === "compatible"
  const wrong = (at: AgentProblem["field"]) => (problem?.field === at ? problem.text : undefined)
  const key = (label: string, hint: string, error?: string) => (
    <Field key={a.provider} label={hinted(label, hint)} error={error} className={field}>
      <Input
        name="apiKey"
        type="password"
        autoComplete="off"
        maxLength={1024}
        value={a.keys[a.provider] ?? ""}
        onChange={(e) => change({ keys: { ...a.keys, [a.provider]: e.target.value } })}
        className={input}
      />
    </Field>
  )
  return (
    <div className="grid min-w-0 gap-4 pt-1 pb-3">
      <SegmentedControl
        aria-label={t("setup.agent.provider")}
        value={a.provider}
        onValueChange={(next) => change({ provider: PROVIDERS.find((p) => p === next) ?? "anthropic" })}
        className="w-full max-sm:grid max-sm:grid-cols-2 [&_[role=radio]]:min-h-9 [&_[role=radio]]:flex-1 max-lg:[&_[role=radio]]:min-h-11"
      >
        {PROVIDERS.map((p: ProviderId) => (
          <SegmentedControlItem key={p} value={p}>
            {providerName(p)}
          </SegmentedControlItem>
        ))}
      </SegmentedControl>
      {own ? (
        <>
          <Field
            label={hinted(t("setup.agent.address"), t("setup.agent.later"))}
            error={wrong("key")}
            className={field}
          >
            <Input
              name="address"
              type="url"
              dir="ltr"
              autoComplete="off"
              value={a.address}
              onChange={(e) => change({ address: e.target.value })}
              className={input}
            />
          </Field>
          <Field
            label={t("setup.agent.modelLabel")}
            description={t("setup.agent.modelHint")}
            error={wrong("model")}
            className={field}
          >
            <Input
              name="model"
              dir="ltr"
              autoComplete="off"
              value={a.model}
              onChange={(e) => change({ model: e.target.value })}
              className={input}
            />
          </Field>
          {key(t("setup.agent.ownKey"), t("setup.agent.ownKeyHint"))}
        </>
      ) : (
        <>
          {key(t("setup.agent.keyLabel", { provider: providerName(a.provider) }), t("setup.agent.later"), wrong("key"))}
          <Note>{t(saved ? "setup.agent.saved" : "setup.agent.model")}</Note>
        </>
      )}
    </div>
  )
}

export function Agent({
  d,
  set,
  open,
  problem,
  connected,
}: StepProps & { problem?: AgentProblem; connected: (p: ProviderId) => boolean }) {
  const a = d.agent
  const change = (next: Partial<AgentDraft>) => set({ agent: { ...a, ...next } })
  return (
    <>
      <Group label={t("setup.agent.legend")} hide>
        <Answer
          type="radio"
          name="agent"
          title={t("setup.agent.key")}
          checked={a.kind === "key"}
          onChange={() => change({ kind: "key" })}
        >
          {t("setup.agent.keyText")}
        </Answer>
        {a.kind === "key" ? <Provider a={a} change={change} problem={problem} saved={connected(a.provider)} /> : null}
        <Answer
          type="radio"
          name="agent"
          title={t("setup.agent.app")}
          checked={a.kind === "app"}
          onChange={() => change({ kind: "app" })}
        >
          {t("setup.agent.appText")}
        </Answer>
        <Answer
          type="radio"
          name="agent"
          title={t("setup.agent.none")}
          checked={a.kind === "none"}
          onChange={() => change({ kind: "none" })}
        />
      </Group>
      {a.kind !== "none" ? (
        <div className="grid justify-items-start">
          <Note>{t("setup.agent.rules")}</Note>
          <Read onClick={() => open("apps")}>
            {t(rulesRead(d) ? "setup.services.agreed" : "setup.agent.readRules")}
          </Read>
        </div>
      ) : null}
    </>
  )
}

export function Allow({ d, set, open }: StepProps) {
  const pick = (ask: boolean) => set({ ask, askTouched: true })
  return (
    <>
      {d.agent.kind !== "none" ? (
        <Group label={t("setup.allow.legend")}>
          {d.ask === undefined ? <Note>{t("setup.allow.custom")}</Note> : null}
          <Answer
            type="radio"
            name="ask"
            title={t("setup.allow.ask")}
            checked={d.ask === true}
            onChange={() => pick(true)}
          >
            {t("setup.allow.askText")}
          </Answer>
          <Answer
            type="radio"
            name="ask"
            title={t("setup.allow.own")}
            checked={d.ask === false}
            onChange={() => pick(false)}
          >
            {t("setup.allow.ownText")}
          </Answer>
          <div className="grid justify-items-start pt-1">
            <Note>{t("setup.allow.note")}</Note>
            <Read onClick={() => open("answers")}>{t("setup.allow.see")}</Read>
          </div>
        </Group>
      ) : null}
      <Rows>
        <SwitchLine
          title={t("setup.allow.traffic")}
          text={t(d.traffic ? "setup.allow.trafficOn" : "setup.allow.trafficOff")}
          checked={d.traffic}
          onChange={(traffic) => set({ traffic })}
          action={<Read onClick={() => open("traffic")}>{t("setup.allow.trafficMore")}</Read>}
        />
        <SwitchLine
          title={t("setup.allow.grants")}
          text={t(d.grants ? "setup.allow.grantsOn" : "setup.allow.grantsOff")}
          checked={d.grants}
          onChange={(grants) => set({ grants })}
        />
      </Rows>
    </>
  )
}

export function NewsLine({ enabled, open }: { enabled: boolean; open: StepProps["open"] }) {
  return (
    <div className="grid justify-items-start">
      <Note>{t(enabled ? "setup.allow.news" : "setup.allow.newsOff")}</Note>
      {enabled ? <Read onClick={() => open("popcan")}>{t("setup.allow.receives")}</Read> : null}
    </div>
  )
}
