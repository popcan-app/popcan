import {
  AlertDialog,
  AlertDialogContent,
  Button,
  ConsentCheck,
  CopyField,
  Dialog,
  DialogContent,
  LinkRow,
  LinkRowList,
  StatusLabel,
  TextButton,
  type Status,
} from "@popcan/ui"
import { Plus, RotateCw } from "lucide-react"
import { useEffect, useState } from "react"
import {
  callsTrunksDelete,
  numbersAccountsDelete,
  numbersAccountsRefresh,
  type CallsOverview,
  type NumbersAccount,
  type NumbersLine,
  type NumbersOverview,
  type NumbersUsage,
  type SipTrunk,
} from "../../api/api.gen"
import { locale, t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { copy, useAct } from "../../lib/act"
import { when } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { settingsPath } from "../settings/map"
import { Failed, openRow, Quiet, soft, Wrong, touch } from "./bits"
import { isBox } from "./box-model"
import { lineName } from "./lines"
import {
  accountState,
  formatMoney,
  hookBase,
  hookState,
  hookURL,
  isProviderAccount,
  trunksFor,
  type Link,
} from "./numbers-model"

const COPIED_MS = 1600

const statuses: Record<Link, Status> = { on: "ok", connecting: "busy", off: "off", failed: "error" }

const trunkFor = (a: NumbersAccount, calls: CallsOverview) => calls.trunks.find((x) => x.id === a.id)

const linesOf = (a: NumbersAccount, overview: NumbersOverview, calls: CallsOverview): NumbersLine[] => {
  const carried = trunkFor(a, calls)?.line
  return overview.lines.filter((l) => l.account === a.id || l.id === carried)
}

function about(a: NumbersAccount, overview: NumbersOverview, calls: CallsOverview, now: number): string {
  const mine = linesOf(a, overview, calls)
  if (isBox(a)) return t("numbers.box.accounts.about", { count: mine.length })
  if (!isProviderAccount(a)) {
    const trunk = trunkFor(a, calls)
    if (!trunk) return t("numbers.account.sip")
    const line = mine[0]
    if (!line) return t("numbers.accounts.about.unused", { server: trunk.host })
    return line.account === a.id
      ? t("numbers.accounts.about.extension", { server: trunk.host, user: trunk.username })
      : t("numbers.accounts.about.carries", { number: line.number })
  }
  const service = t(`numbersp.provider.${a.provider}`)
  return a.checkedAt > 0
    ? t("numbers.accounts.about.checked", { service, count: mine.length, time: when(a.checkedAt, now) })
    : t("numbers.accounts.about.service", { service, count: mine.length })
}

export function AccountList({
  overview,
  calls,
  onOpen,
}: {
  overview: NumbersOverview
  calls: CallsOverview
  onOpen: (id: string) => void
}) {
  const now = useNow(60_000)
  return (
    <LinkRowList variant="plain" className="border-y border-border [&>li:last-child]:border-b-0">
      {overview.accounts.map((a) => {
        const state = accountState(a, trunkFor(a, calls))
        return (
          <LinkRow
            key={a.id}
            className={openRow}
            label={a.name}
            description={
              state.trouble ? (
                <span className="text-danger">{t(`numbers.trouble.${state.trouble}.short`)}</span>
              ) : (
                about(a, overview, calls, now)
              )
            }
            value={
              state.link === "on" && isProviderAccount(a) && hookState(a) === "none"
                ? t("numbers.accounts.noHook")
                : t(`numbers.link.${state.link}`)
            }
            onClick={() => onOpen(a.id)}
          />
        )
      })}
    </LinkRowList>
  )
}

export function Webhook({ account, hookOrigin }: { account: NumbersAccount; hookOrigin: string | undefined }) {
  const [copied, setCopied] = useState(false)
  useEffect(() => {
    if (!copied) return undefined
    const timer = setTimeout(() => setCopied(false), COPIED_MS)
    return () => clearTimeout(timer)
  }, [copied])
  const service = isProviderAccount(account) ? t(`numbersp.provider.${account.provider}`) : ""
  return (
    <div className="grid min-w-0 gap-2">
      <CopyField
        {...kitProps.copyField}
        wrap
        label={t("numbersp.account.hook.label")}
        value={hookURL(hookBase(hookOrigin, window.location.origin), account.hookPath)}
        copied={copied}
        onCopy={(v) => copy(v, () => setCopied(true))}
      />
      {!hookOrigin && (
        <Wrong tone="warn">
          {t("numbers.hook.noAddress", { service })}
          {account.signsUrl ? ` ${t("numbers.hook.signs")}` : ""}{" "}
          <TextButton
            tone="inherit"
            className="underline max-md:min-h-11"
            onClick={() => navigate(settingsPath("address"))}
          >
            {t("numbers.hook.openAddress")}
          </TextButton>
        </Wrong>
      )}
      <Quiet className="text-xs">
        {account.polls ? t("numbers.hook.polls", { service }) : t("numbers.hook.without", { service })}
      </Quiet>
    </div>
  )
}

export function AccountDialog({
  account,
  overview,
  calls,
  usage,
  onClose,
  onChanged,
  onEdit,
  onExtension,
  onCertificate,
  onRemove,
}: {
  account: NumbersAccount
  overview: NumbersOverview
  calls: CallsOverview
  usage: NumbersUsage | undefined
  onClose: () => void
  onChanged: () => void
  onEdit: () => void
  onExtension: () => void
  onCertificate: () => void
  onRemove: () => void
}) {
  const now = useNow(60_000)
  const { busy, error, act } = useAct(onChanged)
  const trunk = trunkFor(account, calls)
  const sip = !isProviderAccount(account)
  const mine = linesOf(account, overview, calls)
  const state = accountState(account, trunk)
  const look = state.trouble === "certificate" && trunk?.certificate !== undefined
  const money = usage?.accounts.find((a) => a.account === account.id)
  const at = sip ? trunk?.registeredAt : account.checkedAt
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        className={touch}
        title={<span dir="auto">{account.name}</span>}
        description={isProviderAccount(account) ? t(`numbersp.provider.${account.provider}`) : t("numbers.account.sip")}
        footer={
          <>
            <Button variant="danger-ghost" className="me-auto -ms-3.5" onClick={onRemove}>
              {t("numbersp.account.remove.action")}
            </Button>
            <Button onClick={onClose}>{t("common.action.close")}</Button>
            {state.trouble && (
              <Button variant="neutral" onClick={look ? onCertificate : onEdit}>
                {look ? t("callsp.trunk.certificate.review") : t("numbers.account.edit")}
              </Button>
            )}
          </>
        }
      >
        <div className="grid min-w-0 gap-5 pt-2">
          <div role="status" className="grid gap-1.5">
            {state.trouble ? (
              <>
                <Wrong>{t(`numbers.trouble.${state.trouble}.short`)}</Wrong>
                <Quiet>{t(`numbers.trouble.${state.trouble}.next`)}</Quiet>
              </>
            ) : (
              <StatusLabel status={statuses[state.link]}>
                {state.link === "on" && at
                  ? t(sip ? "numbers.account.connectedAt" : "numbers.account.checkedAt", { time: when(at, now) })
                  : t(`numbers.link.${state.link}`)}
              </StatusLabel>
            )}
            {!state.trouble && trunk?.addressUnknown && (
              <>
                <Wrong>{t("numbers.account.deaf.short")}</Wrong>
                <Quiet>{t("numbers.account.deaf.next")}</Quiet>
              </>
            )}
          </div>
          <dl className="grid min-w-0 grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2.5 border-y border-border py-4 text-sm">
            {sip ? (
              <SipFacts trunk={trunk} lines={mine} look={look} />
            ) : (
              <>
                <Fact
                  label={t("numbers.account.fact.numbers")}
                  value={mine.map((l) => l.number).join("\n") || t("numbers.account.fact.noNumber")}
                />
                <Fact
                  label={t("numbers.account.fact.balance")}
                  value={money?.hasBalance ? formatMoney(money.balance, locale) : t("numbersp.spending.unknown")}
                />
                <Fact
                  label={t("numbers.account.fact.spent")}
                  value={money?.hasSpend ? formatMoney(money.monthSpend, locale) : t("numbersp.spending.unknown")}
                />
              </>
            )}
          </dl>
          {!sip && (
            <section className="grid min-w-0 gap-2">
              <h3 className="text-sm font-medium">
                {account.hookAt ? t("numbers.account.webhook") : t("numbers.account.webhookUnset")}
              </h3>
              <Webhook account={account} hookOrigin={overview.hookOrigin} />
            </section>
          )}
          <div className="flex flex-wrap gap-2">
            {(!state.trouble || look) && (!sip || trunk) && (
              <Button {...soft} onClick={onEdit}>
                {t("numbers.account.edit")}
              </Button>
            )}
            {sip ? (
              trunk && (
                <Button {...soft} onClick={onExtension}>
                  <Plus aria-hidden />
                  {t("numbers.account.extension")}
                </Button>
              )
            ) : (
              <Button
                {...soft}
                loading={busy !== undefined}
                onClick={() => act("check", () => numbersAccountsRefresh({ id: account.id }))}
              >
                <RotateCw aria-hidden />
                {t("numbers.account.check")}
              </Button>
            )}
          </div>
          <Failed text={error} />
        </div>
      </DialogContent>
    </Dialog>
  )
}

function SipFacts({
  trunk,
  lines,
  look,
}: {
  trunk: SipTrunk | undefined
  lines: readonly NumbersLine[]
  look: boolean
}) {
  if (!trunk) return null
  const line = lines[0]
  const safe = trunk.transport !== "tls" ? "none" : trunk.srtp ? "full" : "half"
  return (
    <>
      <Fact
        label={t("numbers.account.fact.server")}
        value={trunk.domain ? `${trunk.host}, ${trunk.domain}` : trunk.host}
      />
      <Fact label={t("numbers.account.fact.user")} value={trunk.username} />
      <Fact
        label={t("numbers.account.fact.calls")}
        value={
          line
            ? line.label.trim()
              ? `${line.label}, ${line.number}`
              : line.number
            : t("numbers.account.fact.noNumber")
        }
      />
      <Fact label={t("numbers.account.fact.protection")} value={t(`numbers.account.protection.${safe}`)} />
      {trunk.accepted && !look && (
        <Fact label={t("numbers.account.fact.certificate")} value={t("callsp.trunk.certificate.accepted")} />
      )}
    </>
  )
}

function Fact({ label, value }: { label: string; value: string }) {
  return (
    <>
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="min-w-0 whitespace-pre-line tabular-nums [overflow-wrap:anywhere]">{value}</dd>
    </>
  )
}

function consequences(account: NumbersAccount, overview: NumbersOverview, calls: CallsOverview): string {
  const mine = linesOf(account, overview, calls)
  if (isBox(account)) return t("numbers.box.disconnect", { count: mine.length })
  if (isProviderAccount(account))
    return t("numbers.disconnect.service", {
      count: mine.length,
      service: t(`numbersp.provider.${account.provider}`),
    })
  const line = mine[0]
  if (!line) return t("numbers.disconnect.unused")
  if (line.account !== account.id) return t("numbers.disconnect.calls", { number: line.number })
  return t("numbers.disconnect.extension", { name: lineName(line), number: line.number })
}

export function DisconnectDialog({
  account,
  overview,
  calls,
  onClose,
  onDone,
}: {
  account: NumbersAccount
  overview: NumbersOverview
  calls: CallsOverview
  onClose: () => void
  onDone: () => void
}) {
  const [too, setToo] = useState(true)
  const { busy, error, act } = useAct(onDone)
  const box = isBox(account)
  const service = box || isProviderAccount(account)
  const beside = isProviderAccount(account) && trunksFor(account.id, overview.lines, calls.trunks).length > 0
  const go = () =>
    act("disconnect", () =>
      (service
        ? numbersAccountsDelete({ id: account.id, sip: box || (beside && too) })
        : callsTrunksDelete({ id: account.id })
      ).then(onClose),
    )
  return (
    <AlertDialog open onOpenChange={(open) => !open && onClose()}>
      <AlertDialogContent
        {...kitProps.alertDialogContent}
        title={t("numbers.disconnect.title", { name: account.name })}
        description={consequences(account, overview, calls)}
        confirmLabel={t("numbersp.account.remove.action")}
        confirming={busy !== undefined}
        onConfirm={(e) => {
          e.preventDefault()
          go()
        }}
      >
        {beside && (
          <ConsentCheck className="pt-2 text-sm" checked={too} onCheckedChange={setToo}>
            {t("numbers.disconnect.sip")}
            {!too && <span className="block text-muted-foreground">{t("numbers.disconnect.sipStay")}</span>}
          </ConsentCheck>
        )}
        <Failed text={error} />
      </AlertDialogContent>
    </AlertDialog>
  )
}
