import {
  ActorTag,
  Button,
  Dialog,
  DialogContent,
  GiftCardView,
  OrderDetail,
  PassView,
  PromoCodesPane,
  ReceiptView,
  SubscriptionView,
  TicketView,
  WidgetCode,
} from "@popcan/ui"
import { ArrowLeft, Box, Eye, Plus, RefreshCw, Smartphone, Ticket } from "lucide-react"
import { useMemo, useState, type ReactNode } from "react"
import type { WalletActInput, WalletItem, WalletTx } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { shortDate } from "../lib/format"
import {
  actorKind,
  canOpen,
  charges,
  chargesInYear,
  colorOf,
  daysLeft,
  drawn,
  faceCode,
  has,
  hasCode,
  orderLocker,
  orderSteps,
  printedNumber,
  promoCode,
  returnWindow,
  squareModules,
  ticketWhen,
  toPromoCode,
  trialOf,
  warranty,
} from "./wallet-model"

export interface Ops {
  now: number
  act: (it: WalletItem, action?: WalletActInput["action"]) => void
  open: (id: string) => void
  reveal: (id: string) => void
  revealed: Readonly<Record<string, string>>
  copy: (text: string) => void
}

function Pane({ children }: { children: ReactNode }) {
  return <div className="grid max-w-240 min-w-0 content-start gap-4 p-5 max-md:w-full max-md:px-4">{children}</div>
}

export function Source({ it }: { it: WalletItem }) {
  return (
    <>
      <span>{t("wallet.source.foundBy")}</span>
      <ActorTag actor={actorKind(it.by.kind)} detail={it.by.name || undefined} size="sm" />
    </>
  )
}

export function CodeView({ it, label }: { it: WalletItem; label: string }) {
  const code = drawn(it.code)
  return code.bars ? (
    <WidgetCode kind="barcode" bars={code.bars} label={label} caption={printedNumber(it)} />
  ) : (
    <WidgetCode kind="qr" modules={code.modules ?? []} label={label} caption={printedNumber(it)} />
  )
}

export function SecretCode({ it, ops, label }: { it: WalletItem; ops: Ops; label: string }) {
  if (!it.hasSecret) return null
  const value = ops.revealed[it.id]
  return value === undefined ? (
    <Button onClick={() => ops.reveal(it.id)}>
      <Eye aria-hidden />
      {label}
    </Button>
  ) : (
    <span className="flex min-w-0 items-center gap-2">
      <code dir="ltr" className="min-w-0 font-mono tracking-wider [overflow-wrap:anywhere]">
        {value}
      </code>
      <Button size="sm" variant="ghost" onClick={() => ops.copy(value)}>
        {t("wallet.secret.copy")}
      </Button>
    </span>
  )
}

export function OrderPane({ it, ops }: { it: WalletItem; ops: Ops }) {
  const d = it.data
  const locker = orderLocker(it, ops.now)
  const steps = orderSteps(it)
  return (
    <Pane>
      <OrderDetail
        {...kitProps.orderDetail}
        title={it.title}
        subtitle={[it.subtitle, d.carrier, d.tracking].filter(Boolean).join(" · ") || undefined}
        storeName={it.app || undefined}
        color={colorOf(it.color)}
        steps={steps}
        current={Math.min(d.step ?? 0, Math.max(steps.length - 1, 0))}
        delivered={it.status === "done"}
        eta={it.deadline ? shortDate(it.deadline) : ""}
        locker={
          locker
            ? {
                ...locker,
                modules: squareModules(it.code),
                slug: it.stashSlug || undefined,
                code: ops.revealed[it.id],
              }
            : undefined
        }
        onRevealCode={locker && it.hasSecret ? () => ops.reveal(it.id) : undefined}
        items={(d.lines ?? []).map((l, i) => ({ id: String(i), name: l.label, qty: l.qty ?? "", price: l.value }))}
        total={d.total ?? ""}
        actions={
          <>
            {canOpen(it) ? (
              <Button variant="primary" onClick={() => ops.open(it.id)}>
                <Box aria-hidden />
                {t("wallet.orders.track")}
              </Button>
            ) : has(it, "track") ? (
              <Button variant="primary" onClick={() => ops.act(it, "track")}>
                <Box aria-hidden />
                {t("wallet.orders.track")}
              </Button>
            ) : null}
            {has(it, "return") ? (
              <Button onClick={() => ops.act(it, "return")}>
                <ArrowLeft aria-hidden className="rtl:-scale-x-100" />
                {t("wallet.orders.startReturn")}
              </Button>
            ) : null}
            {!locker ? <SecretCode it={it} ops={ops} label={t("wallet.secret.reveal")} /> : null}
          </>
        }
        source={<Source it={it} />}
      />
    </Pane>
  )
}

export function TicketPane({ it, ops }: { it: WalletItem; ops: Ops }) {
  const [full, setFull] = useState(false)
  const when = ticketWhen(it)
  const modules = useMemo(() => squareModules(it.code), [it.code])
  return (
    <Pane>
      <TicketView
        {...kitProps.ticketView}
        appName={it.app || it.title}
        color={colorOf(it.color) ?? "blue"}
        icon={<Ticket />}
        date={when.date}
        headline={it.data.headline || it.subtitle || ""}
        title={it.title}
        subtitle={it.data.headline ? it.subtitle : undefined}
        time={when.time}
        fields={(it.data.fields ?? []).slice(0, 3)}
        modules={modules}
        actions={
          <>
            {hasCode(it) ? (
              <Button variant="primary" onClick={() => setFull(true)}>
                <Eye aria-hidden />
                {t("wallet.tickets.fullScreen")}
              </Button>
            ) : null}
            {canOpen(it) ? (
              <Button onClick={() => ops.open(it.id)}>
                <Smartphone aria-hidden />
                {t("wallet.open.inApp")}
              </Button>
            ) : null}
            <SecretCode it={it} ops={ops} label={t("wallet.secret.reveal")} />
          </>
        }
        source={<Source it={it} />}
      />
      <Dialog open={full} onOpenChange={setFull}>
        <DialogContent {...kitProps.dialogContent} title={it.title}>
          <CodeView it={it} label={t("wallet.tickets.code")} />
        </DialogContent>
      </Dialog>
    </Pane>
  )
}

export function SubPane({ it, tx, ops }: { it: WalletItem; tx: readonly WalletTx[]; ops: Ops }) {
  const d = it.data
  const trial = trialOf(it)
  const count = chargesInYear(tx, ops.now)
  return (
    <Pane>
      <SubscriptionView
        {...kitProps.subscriptionView}
        name={it.title}
        appName={it.app || undefined}
        color={colorOf(it.color)}
        usage={d.usage || undefined}
        price={d.price ?? ""}
        period={d.period || "month"}
        nextCharge={it.deadline ? shortDate(it.deadline) : ""}
        daysLeft={daysLeft(it.deadline, ops.now)}
        yearTotal={d.yearTotal ?? ""}
        yearHint={count > 0 ? t("wallet.subs.year.charges", { count }) : t("wallet.subs.year.nothing")}
        charges={charges(tx)}
        trial={trial}
        idle={d.idleDays ? { days: d.idleDays, spent: d.spent ?? "" } : undefined}
        onCancelTrial={trial && has(it, "cancelTrial") ? () => ops.act(it, "cancelTrial") : undefined}
        onKeepTrial={trial ? () => ops.act(it, "keepTrial") : undefined}
        actions={
          <>
            {canOpen(it) ? (
              <Button onClick={() => ops.open(it.id)}>
                <Smartphone aria-hidden />
                {t("wallet.subs.manage")}
              </Button>
            ) : null}
            {!trial && has(it, "cancel") ? (
              <Button variant="danger-ghost" onClick={() => ops.act(it, "cancel")}>
                {t("wallet.subs.cancel")}
              </Button>
            ) : null}
          </>
        }
        source={<Source it={it} />}
      />
    </Pane>
  )
}

export function ReceiptPane({ it, ops }: { it: WalletItem; ops: Ops }) {
  const d = it.data
  const win = returnWindow(it, ops.now)
  const bars = useMemo(() => faceCode(it).bars, [it])
  return (
    <Pane>
      <ReceiptView
        {...kitProps.receiptView}
        store={it.title}
        appName={it.app || undefined}
        color={colorOf(it.color)}
        date={shortDate(it.createdAt)}
        number={printedNumber(it) ?? ""}
        lines={(d.lines ?? []).map((l, i) => ({ id: String(i), name: l.label, price: l.value }))}
        total={d.total ?? ""}
        bars={bars}
        returnWindow={win}
        warranty={warranty(it)}
        actions={
          win && has(it, "return") ? (
            <Button variant="primary" onClick={() => ops.act(it, "return")}>
              <ArrowLeft aria-hidden className="rtl:-scale-x-100" />
              {t("wallet.receipts.startReturn")}
            </Button>
          ) : null
        }
        source={<Source it={it} />}
      />
    </Pane>
  )
}

export function GiftPane({ it, ops }: { it: WalletItem; ops: Ops }) {
  const d = it.data
  return (
    <Pane>
      <GiftCardView
        {...kitProps.giftCardView}
        name={it.app || it.title}
        number={printedNumber(it)}
        color={colorOf(it.color)}
        balance={[it.balance, it.unit].filter(Boolean).join(" ")}
        total={d.total ?? ""}
        left={d.left ?? 0}
        of={d.of ?? 0}
        validUntil={it.deadline ? shortDate(it.deadline) : ""}
        pinSlug={it.stashSlug || undefined}
        actions={
          <>
            {has(it, "refresh") ? (
              <Button onClick={() => ops.act(it, "refresh")}>
                <RefreshCw aria-hidden />
                {t("wallet.gifts.check")}
              </Button>
            ) : null}
            {canOpen(it) ? (
              <Button onClick={() => ops.open(it.id)}>
                <Smartphone aria-hidden />
                {t("wallet.open.inApp")}
              </Button>
            ) : null}
            <SecretCode it={it} ops={ops} label={t("wallet.secret.reveal")} />
          </>
        }
        source={<Source it={it} />}
      />
    </Pane>
  )
}

export function PassPane({ it, ops }: { it: WalletItem; ops: Ops }) {
  const d = it.data
  return (
    <Pane>
      <PassView
        {...kitProps.passView}
        name={it.title}
        subtitle={it.app || undefined}
        color={colorOf(it.color)}
        value={it.balance ?? ""}
        detail={it.unit || undefined}
        used={d.progress || undefined}
        usedLabel={t("wallet.passes.used", { name: it.title })}
        live={d.live}
        fields={d.fields}
        actions={
          <>
            {has(it, "extend") ? (
              <Button variant="primary" onClick={() => ops.act(it, "extend")}>
                <Plus aria-hidden />
                {t("wallet.passes.action.extend")}
              </Button>
            ) : null}
            {has(it, "topUp") ? (
              <Button variant="primary" onClick={() => ops.act(it, "topUp")}>
                <Plus aria-hidden />
                {t("wallet.passes.action.topUp")}
              </Button>
            ) : null}
            {has(it, "stop") ? (
              <Button variant="danger-ghost" onClick={() => ops.act(it, "stop")}>
                {t("wallet.passes.action.stop")}
              </Button>
            ) : null}
            <SecretCode it={it} ops={ops} label={t("wallet.passes.action.entryCode")} />
          </>
        }
        source={<Source it={it} />}
      />
    </Pane>
  )
}

export function PromoPane({
  items,
  selected,
  onSelect,
  onAdd,
  ops,
}: {
  items: readonly WalletItem[]
  selected?: string
  onSelect: (id: string) => void
  onAdd: () => void
  ops: Ops
}) {
  const codes = useMemo(() => items.map((it) => toPromoCode(it, ops.now)), [items, ops.now])
  const current = items.find((it) => it.id === selected) ?? items[0]
  const byCode = (code: string) => items.find((it) => promoCode(it) === code)
  return (
    <Pane>
      <PromoCodesPane
        {...kitProps.promoCodesPane}
        codes={codes}
        selectedCode={current ? promoCode(current) : undefined}
        onSelect={(code) => {
          const it = byCode(code)
          if (it) onSelect(it.id)
        }}
        onCopy={ops.copy}
        onAdd={onAdd}
        onCheckout={
          current && has(current, "checkout")
            ? (code) => {
                const it = byCode(code)
                if (it) ops.act(it, "checkout")
              }
            : undefined
        }
      />
    </Pane>
  )
}
