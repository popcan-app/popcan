import { cn, Field, Input, RadioGroup, RadioGroupItem, Switch } from "@popcan/ui"
import { useId, useState } from "react"
import { sendLimits, type AgentStatus, type SendUsage } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import type { Settings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { useShellStatus } from "../../shell/status"
import { currencyCode, parseLimit } from "../agent-model"
import {
  parseDayLimit,
  presetChanges,
  presetOf,
  QUESTIONS,
  SEND,
  SPEND,
  WORK,
  type Change,
  type Preset,
} from "./agent-policy-model"
import { Act, Choose, Dlg, DlgActions, Group, Quiet, Row } from "./quiet"
import { CHANNELS, usedText, type Channel } from "./send-limits-model"

const DAY_KEYS = { sms: "agents.smsDay", mail: "agents.mailDay" } as const
const PAYMENT = "agents.payLimit"
const PAY_DAY = "agents.payDayLimit"
const CURRENCY = "agents.payCurrency"

type Apply = (changes: readonly Change[]) => Promise<boolean>

function DayLimit({
  s,
  channel,
  usage,
  onApply,
}: {
  s: Settings
  channel: Channel
  usage: SendUsage | undefined
  onApply: Apply
}) {
  const k = DAY_KEYS[channel]
  const saved = s.get(k)
  const [draft, setDraft] = useState(saved)
  const value = parseDayLimit(draft)
  const id = useId()
  const name = t(`approvals.send.${channel}.day`)
  return (
    <div className="flex min-w-0 items-center gap-3 text-sm">
      <Input
        aria-label={name}
        aria-describedby={id}
        aria-invalid={value === undefined || undefined}
        inputMode="numeric"
        autoComplete="off"
        maxLength={7}
        value={draft}
        onChange={(e) => setDraft(e.target.value)}
        onBlur={() => {
          if (value !== undefined && value !== saved)
            void onApply([[k, value]]).then((ok) => {
              if (!ok) setDraft(saved)
            })
        }}
        className="w-20 tabular-nums max-md:min-h-11"
      />
      <span className="min-w-0">
        {name}
        <span
          id={id}
          className={cn("block text-xs", value === undefined ? "text-danger" : "text-muted-foreground")}
          role={value === undefined ? "alert" : undefined}
        >
          {value === undefined ? t("approvals.send.dayError") : usedText(usage?.[channel].day, "day")}
        </span>
      </span>
    </div>
  )
}

function PayDialog({
  s,
  turnOn,
  onClose,
  onApply,
}: {
  s: Settings
  turnOn: boolean
  onClose: () => void
  onApply: Apply
}) {
  const form = useId()
  const [each, setEach] = useState(s.get(PAYMENT))
  const [day, setDay] = useState(s.get(PAY_DAY))
  const [money, setMoney] = useState(s.get(CURRENCY))
  const payment = parseLimit(each)
  const perDay = parseLimit(day)
  const currency = currencyCode(money)
  const amounts = payment !== undefined && perDay !== undefined
  return (
    <Dlg
      onClose={onClose}
      title={t(turnOn ? "approvals.spend.confirm.title" : "approvals.spend.limits")}
      description={t("approvals.spend.confirm.description")}
      footer={
        <DlgActions
          onCancel={onClose}
          form={form}
          label={t(turnOn ? "approvals.spend.confirm.submit" : "common.action.save")}
          disabled={!amounts || !currency}
        />
      }
    >
      <form
        id={form}
        className="grid min-w-0 grid-cols-[1fr_1fr_5.5rem] gap-3 max-md:grid-cols-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (!payment || !perDay || !currency) return
          const wanted: Change[] = [
            [PAYMENT, payment],
            [PAY_DAY, perDay],
            [CURRENCY, currency],
            [SPEND, "limit"],
          ]
          onClose()
          void onApply(wanted.filter(([k, v]) => s.get(k) !== v))
        }}
      >
        <Field label={t("approvals.payLimit.label")}>
          <Input inputMode="numeric" maxLength={7} value={each} onChange={(e) => setEach(e.target.value)} />
        </Field>
        <Field label={t("approvals.payDayLimit.label")}>
          <Input inputMode="numeric" maxLength={7} value={day} onChange={(e) => setDay(e.target.value)} />
        </Field>
        <Field label={t("approvals.payCurrency.label")}>
          <Input dir="ltr" maxLength={3} value={money} onChange={(e) => setMoney(e.target.value.toUpperCase())} />
        </Field>
      </form>
      {(!amounts || !currency) && (
        <p role="alert" className="text-sm text-danger">
          {t(amounts ? "approvals.payCurrency.bad" : "approvals.payLimit.bad")}
        </p>
      )}
    </Dlg>
  )
}

export function PolicyRows({
  s,
  status,
  usage,
  busy,
  onApply,
}: {
  s: Settings
  status: AgentStatus | undefined
  usage: SendUsage | undefined
  busy?: boolean
  onApply: Apply
}) {
  const [paying, setPaying] = useState<"on" | "change">()
  const works = useId()
  const ready = s.def(WORK) !== undefined
  const on = s.get(WORK) === "true"
  const preset = ready ? presetOf(s.get) : undefined
  return (
    <>
      <div className="flex min-w-0 items-center gap-6 border-y border-border py-4">
        <div className="grid min-w-0 flex-1 gap-0.5">
          <h3 id={works} className="text-md font-medium">
            {t("approvals.work.label")}
          </h3>
          <p role="status" className="text-sm text-muted-foreground">
            {ready && t(on ? "approvals.work.on" : "approvals.work.off")}
          </p>
        </div>
        <Switch
          aria-labelledby={works}
          disabled={!ready}
          checked={on}
          onCheckedChange={(next) => void onApply([[WORK, String(next)]])}
          className="max-md:before:-inset-3.5"
        />
      </div>
      <Group
        title={t("approvals.title")}
        description={ready ? (on ? !preset && t("approvals.preset.own") : t("approvals.preset.paused")) : undefined}
        className="[&>[data-slot=settings-group-box]]:border-t-0"
      >
        <RadioGroup
          aria-label={t("approvals.preset.label")}
          value={preset ?? ""}
          disabled={!ready || busy}
          onValueChange={(v) => void onApply(presetChanges(s.get, v as Preset))}
          className="grid-cols-2 gap-3 pb-3 max-md:grid-cols-1"
        >
          {(["ask", "alone"] as const).map((p) => (
            <RadioGroupItem
              key={p}
              value={p}
              label={t(`approvals.preset.${p}`)}
              description={t(`approvals.preset.${p}Hint`)}
              className="rounded-xl p-3.5 inset-ring inset-ring-border hover:bg-hover has-data-[state=checked]:bg-hover has-data-[state=checked]:inset-ring-foreground/45"
            />
          ))}
        </RadioGroup>
        {ready &&
          QUESTIONS.map((q) => {
            const answer = s.get(q.key)
            return (
              <div key={q.key} className="min-w-0">
                <Row
                  label={t(q.label)}
                  hint={t(
                    q.key === SEND || q.key === SPEND
                      ? `approvals.${q.key === SEND ? "send" : "spend"}.hint.${answer === "never" || answer === "limit" ? answer : "ask"}`
                      : q.description,
                  )}
                >
                  <Choose
                    label={t(q.label)}
                    value={answer}
                    disabled={busy}
                    options={q.answers.map((a) => ({ value: a.value, label: t(a.label) }))}
                    onValueChange={(v) =>
                      q.key === SPEND && v === "limit" ? setPaying("on") : void onApply([[q.key, v]])
                    }
                    className="text-foreground"
                  />
                </Row>
                {q.key === SEND && answer === "limit" && (
                  <div className="flex min-w-0 flex-wrap gap-x-10 gap-y-3 pb-4">
                    {CHANNELS.map((c) => (
                      <DayLimit key={`${c}:${s.get(DAY_KEYS[c])}`} s={s} channel={c} usage={usage} onApply={onApply} />
                    ))}
                  </div>
                )}
                {q.key === SPEND && answer === "limit" && (
                  <div className="flex min-w-0 items-center gap-x-4 pb-4 text-sm">
                    <span className="min-w-0 flex-1">
                      {t("approvals.spend.now", {
                        payment: s.get(PAYMENT),
                        day: s.get(PAY_DAY),
                        currency: s.get(CURRENCY),
                      })}
                    </span>
                    <Act aria-label={t("approvals.spend.changeLimits")} onClick={() => setPaying("change")}>
                      {t("settings.action.change")}
                    </Act>
                  </div>
                )}
              </div>
            )
          })}
      </Group>
      <div className="grid min-w-0 gap-2.5">
        <Quiet>{t("approvals.tapping")}</Quiet>
        <Quiet>{t("approvals.narrow")}</Quiet>
        {status && <Quiet>{t("approvals.expire.description", { minutes: status.approvalMinutes })}</Quiet>}
      </div>
      {paying && <PayDialog s={s} turnOn={paying === "on"} onClose={() => setPaying(undefined)} onApply={onApply} />}
    </>
  )
}

/** The owner's answers about agents. Only their own session changes them, and some of them only a recent one. */
export function AgentPolicy({
  s,
  status,
  onSaved,
}: {
  s: Settings
  status: AgentStatus | undefined
  onSaved: () => void
}) {
  const [busy, setBusy] = useState(false)
  const usage = useQuery("send-limits", () => sendLimits(), 30_000)
  const shell = useShellStatus()
  const apply = (changes: readonly Change[]) => {
    setBusy(true)
    return attempt(async () => {
      try {
        for (const [key, value] of changes) await s.put(key, value)
      } finally {
        s.reload()
        usage.reload()
        shell.reload()
        onSaved()
      }
    }).finally(() => setBusy(false))
  }
  return <PolicyRows s={s} status={status} usage={usage.data} busy={busy} onApply={apply} />
}
