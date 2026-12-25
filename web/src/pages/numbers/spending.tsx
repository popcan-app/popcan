import { Button, cn, Dialog, DialogContent, Field, Input, Meter } from "@popcan/ui"
import { useId, useState } from "react"
import type { NumbersAccount, NumbersMoney, NumbersUsage } from "../../api/api.gen"
import { locale, t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { Quiet, Section, soft, Wrong, type Settings, touch } from "./bits"
import {
  centsFromInput,
  centsToInput,
  formatMoney,
  isProviderAccount,
  limitChanges,
  messagesFromInput,
  monthMoney,
  nextMonth,
  priceUnknownNames,
  sendingNow,
} from "./numbers-model"

export const nextMonthText = (since: number) =>
  new Intl.DateTimeFormat(locale, { day: "numeric", month: "long", timeZone: "UTC" }).format(nextMonth(since) * 1000)

function Used({ total, rest, share }: { total: string; rest: string; share: number }) {
  return (
    <div className="grid min-w-0 gap-2.5">
      <p className="min-w-0 text-sm text-muted-foreground">
        <span className="text-2xl leading-none font-medium tracking-tight text-foreground tabular-nums">{total}</span>{" "}
        {rest}
      </p>
      {share > 0 && (
        <Meter
          label={t("numbers.month.used")}
          value={Math.min(share, 1)}
          max={1}
          tone={share >= 1 ? "danger" : "primary"}
          valueText={`${total} ${rest}`}
        />
      )}
    </div>
  )
}

const limitIn = (m: NumbersMoney, cents: number) =>
  formatMoney({ currency: m.currency, micros: cents * 10_000 }, locale)

export function SpendingSection({
  usage,
  accounts,
  paused,
  onLimits,
}: {
  usage: NumbersUsage
  accounts: readonly NumbersAccount[]
  paused: boolean
  onLimits: () => void
}) {
  const money = monthMoney(usage)
  const { stopAtCents, stopAtMessages, sent } = usage
  const now = sendingNow(paused, usage)
  const services = accounts.filter(isProviderAccount)
  const balance = services.length === 1 ? usage.accounts.find((a) => a.hasBalance)?.balance : undefined
  const unpriced = priceUnknownNames(usage, accounts)
  return (
    <Section part="month" title={t("numbers.month.title")} lead={t("numbers.month.lead")}>
      <div className="grid min-w-0 gap-4 border-y border-border py-5">
        <div className="flex min-w-0 flex-wrap items-start gap-x-6 gap-y-4">
          <div className={cn("grid min-w-0 flex-1 basis-56 gap-x-8 gap-y-5", money.length > 1 && "sm:grid-cols-2")}>
            {money.length === 0 ? (
              <Used
                total={t("numbers.month.smsCount", { count: sent })}
                rest={
                  stopAtMessages > 0
                    ? t("numbers.month.of", { limit: String(stopAtMessages) })
                    : t("numbers.month.smsSent")
                }
                share={stopAtMessages > 0 ? sent / stopAtMessages : 0}
              />
            ) : (
              money.map((m) => (
                <Used
                  key={m.currency}
                  total={formatMoney(m, locale)}
                  rest={
                    stopAtCents > 0
                      ? t("numbers.month.of", { limit: limitIn(m, stopAtCents) })
                      : t("numbers.month.noLimit")
                  }
                  share={stopAtCents > 0 ? m.micros / (stopAtCents * 10_000) : 0}
                />
              ))
            )}
          </div>
          <Button {...soft} onClick={onLimits}>
            {now === "limit" ? t("numbers.month.raise") : t("numbers.month.change")}
          </Button>
        </div>
        {now === "limit" ? (
          <Wrong>{t("numbers.month.limit", { date: nextMonthText(usage.since) })}</Wrong>
        ) : (
          <>
            {now === "price" && (
              <Wrong tone="warn">
                {t("numbers.month.price", { services: unpriced.join(", "), count: unpriced.length })}
              </Wrong>
            )}
            <Quiet>
              {[
                money.length === 0
                  ? t("numbers.month.unknown")
                  : stopAtMessages > 0
                    ? t("numbers.month.sentOf", { count: sent, limit: stopAtMessages })
                    : t("numbers.month.sent", { count: sent }),
                money.length > 1 && stopAtCents > 0 && t("numbers.month.currencies"),
                balance && t("numbers.month.balance", { amount: formatMoney(balance, locale) }),
              ]
                .filter(Boolean)
                .join(" ")}
            </Quiet>
          </>
        )}
      </div>
    </Section>
  )
}

export function LimitsDialog({
  usage,
  settings,
  onClose,
  onChanged,
}: {
  usage: NumbersUsage
  settings: Settings
  onClose: () => void
  onChanged: () => void
}) {
  const form = useId()
  const [money, setMoney] = useState(centsToInput(usage.stopAtCents))
  const [messages, setMessages] = useState(usage.stopAtMessages > 0 ? String(usage.stopAtMessages) : "")
  const [tried, setTried] = useState(false)
  const [busy, setBusy] = useState(false)
  const save = async () => {
    setTried(true)
    const changes = limitChanges(usage, money, messages)
    if (!changes) return
    setBusy(true)
    for (const [key, value] of changes) if (!(await settings.put(key, value))) return setBusy(false)
    onChanged()
    onClose()
  }
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        className={touch}
        title={t("numbers.limits.title")}
        description={t("numbers.limits.about")}
        footer={
          <>
            <Button onClick={onClose}>{t("common.action.cancel")}</Button>
            <Button variant="neutral" type="submit" form={form} loading={busy}>
              {t("common.action.save")}
            </Button>
          </>
        }
      >
        <form
          id={form}
          noValidate
          className="grid gap-4 pt-2"
          onSubmit={(e) => {
            e.preventDefault()
            void save()
          }}
        >
          <Field
            label={t("numbers.limits.money.label")}
            description={t("numbers.limits.money.about")}
            error={tried && centsFromInput(money) === undefined ? t("numbers.limits.money.bad") : undefined}
          >
            <Input
              dir="ltr"
              inputMode="decimal"
              maxLength={10}
              placeholder={t("numbersp.spending.limit.none")}
              value={money}
              onChange={(e) => setMoney(e.target.value)}
            />
          </Field>
          <Field
            label={t("numbers.limits.sms.label")}
            error={tried && messagesFromInput(messages) === undefined ? t("numbers.limits.sms.bad") : undefined}
          >
            <Input
              dir="ltr"
              inputMode="numeric"
              maxLength={7}
              placeholder={t("numbersp.spending.limit.none")}
              value={messages}
              onChange={(e) => setMessages(e.target.value)}
            />
          </Field>
          <Quiet className="text-xs">{t("numbers.limits.empty")}</Quiet>
        </form>
      </DialogContent>
    </Dialog>
  )
}
