import {
  ActorTag,
  Button,
  Chip,
  DataTable,
  Dialog,
  DialogContent,
  Empty,
  GiftCardView,
  LoyaltyCardFace,
  Meter,
  OfferCard,
  OfferDialog,
  OrderDetail,
  PassView,
  PromoCodesPane,
  ReceiptView,
  SectionHeading,
  SubscriptionView,
  TicketView,
  WidgetCode,
  type DataTableColumn,
  type Offer,
  type OfferKind,
} from "@popcan/ui"
import {
  ArrowLeft,
  Bot,
  Box,
  Clock,
  Eye,
  Gift,
  Percent,
  Plus,
  Receipt,
  RefreshCw,
  ScanBarcode,
  Smartphone,
  Star,
  Ticket,
  type LucideIcon,
} from "lucide-react"
import { useMemo, useState, type ReactNode } from "react"
import type { WalletActInput, WalletItem, WalletTx } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { shortDate } from "../lib/format"
import { Dock } from "../lib/page-parts"
import { useNarrow } from "../lib/use-narrow"
import {
  activatable,
  actorKind,
  canOpen,
  charges,
  chargesInYear,
  colorOf,
  daysLeft,
  drawn,
  faceCode,
  filterOffers,
  has,
  hasCode,
  liveOffer,
  iconSrc,
  logoSrc,
  offerFilters,
  orderLocker,
  orderSteps,
  printedNumber,
  promoCode,
  returnWindow,
  squareModules,
  ticketWhen,
  toLoyaltyCard,
  toOffer,
  toPromoCode,
  trialOf,
  warranty,
  type OfferFilter,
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

function SectionHead({ title, children }: { title: string; children?: ReactNode }) {
  return <SectionHeading title={title} action={children} as="h2" variant="title" className="px-0" />
}

export function Source({ it }: { it: WalletItem }) {
  return (
    <>
      <span>{t("wallet.source.foundBy")}</span>
      <ActorTag actor={actorKind(it.by.kind)} detail={it.by.name || undefined} size="sm" />
    </>
  )
}

function CodeView({ it, label }: { it: WalletItem; label: string }) {
  const code = drawn(it.code)
  return code.bars ? (
    <WidgetCode kind="barcode" bars={code.bars} label={label} caption={printedNumber(it)} />
  ) : (
    <WidgetCode kind="qr" modules={code.modules ?? []} label={label} caption={printedNumber(it)} />
  )
}

function SecretCode({ it, ops, label }: { it: WalletItem; ops: Ops; label: string }) {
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

const offerIcons: Record<OfferKind, LucideIcon> = { activate: Star, code: Percent, coupon: Receipt, info: Gift }

export function fullOffer(it: WalletItem, running: ReadonlySet<string>, card?: WalletItem): Offer {
  const base = toOffer(it, running, card)
  const Icon = offerIcons[base.kind]
  const app = base.paint ? iconSrc(it) : undefined
  const code = base.kind === "code" || base.kind === "coupon" ? drawn(it.code) : {}
  return {
    ...base,
    icon: app ? <img src={app} alt="" className="size-full rounded-[inherit] object-cover" /> : <Icon />,
    ...code,
  }
}

const historyColumns: readonly DataTableColumn<WalletTx>[] = [
  { id: "kind", header: t("wallet.history.column.kind"), cell: (r) => r.kind ?? "" },
  {
    id: "what",
    header: t("wallet.history.column.what"),
    cell: (r) => <span className="block max-w-80 truncate">{r.what}</span>,
  },
  {
    id: "amount",
    header: t("wallet.history.column.amount"),
    align: "end",
    cell: (r) => <span className="tabular-nums">{r.amount}</span>,
  },
  {
    id: "when",
    header: t("wallet.history.column.when"),
    align: "end",
    cell: (r) => <span className="text-muted-foreground tabular-nums">{shortDate(r.at)}</span>,
  },
]

export function CardMain({
  it,
  offers,
  tx,
  running,
  onActivate,
  ops,
}: {
  it: WalletItem
  offers: readonly WalletItem[]
  tx: readonly WalletTx[]
  running: ReadonlySet<string>
  onActivate: (ids: string[]) => void
  ops: Ops
}) {
  const narrow = useNarrow()
  const [filter, setFilter] = useState<OfferFilter>("all")
  const [openId, setOpenId] = useState<string | null>(null)
  const [till, setTill] = useState(false)
  const logo = logoSrc(it)
  const card = useMemo(
    () => ({
      ...toLoyaltyCard(it),
      logo: logo ? (
        <img src={logo} alt={t("wallet.cards.logo", { name: it.app || it.title })} className="size-full object-cover" />
      ) : undefined,
    }),
    [it, logo],
  )
  const face = useMemo(() => faceCode(it), [it])
  const live = useMemo(() => offers.filter(liveOffer), [offers])
  const list = useMemo(() => live.map((o) => fullOffer(o, running, it)), [live, running, it])
  const todo = activatable(live, running)
  const shown = filterOffers(list, filter)
  const open = list.find((o) => o.id === openId) ?? null
  const openItem = offers.find((o) => o.id === openId)
  const d = it.data
  return (
    <>
      <Pane>
        <div className="mb-2 grid min-w-0 items-start gap-5 xl:grid-cols-[minmax(0,25rem)_minmax(0,1fr)]">
          <LoyaltyCardFace {...kitProps.loyaltyCardFace} card={card} bars={face.bars} modules={face.modules} />
          <div className="grid min-w-0 content-start gap-3">
            <div className="grid min-w-0 gap-0.5 text-sm">
              <span className="text-muted-foreground">{t("wallet.cards.balance.label")}</span>
              <b className="text-[1.375rem] font-semibold tracking-tight tabular-nums" dir="auto">
                {it.balance} <small className="text-sm font-medium text-muted-foreground">{it.unit}</small>
              </b>
              {it.balanceValue ? (
                <span className="text-muted-foreground tabular-nums" dir="auto">
                  {t("wallet.cards.balance.value", { value: it.balanceValue })}
                </span>
              ) : null}
            </div>
            {d.progress ? (
              <div className="grid min-w-0 gap-0.5 text-sm">
                <span className="text-muted-foreground">
                  {d.stamps ? t("wallet.cards.reward.label") : t("wallet.cards.tier.label")}
                </span>
                <b className="truncate text-[1.375rem] font-semibold tracking-tight" dir="auto">
                  {d.tierNext || d.tier}
                </b>
                <Meter
                  value={d.progress}
                  label={d.stamps ? t("wallet.cards.reward.progress") : t("wallet.cards.tier.progress")}
                  tone="ok"
                  className="mt-1"
                />
              </div>
            ) : null}
            {d.note ? (
              <p className="flex min-w-0 items-center gap-1.5 rounded-lg bg-warn-soft px-2.5 py-2 text-xs font-medium text-warn [&_svg]:size-3.5 [&_svg]:shrink-0">
                <Clock aria-hidden />
                <span className="min-w-0 [overflow-wrap:anywhere]" dir="auto">
                  {d.note}
                </span>
              </p>
            ) : null}
            <p className="flex min-w-0 flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
              <Source it={it} />
            </p>
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              {has(it, "refresh") ? (
                <Button onClick={() => ops.act(it, "refresh")}>
                  <RefreshCw aria-hidden />
                  {t("wallet.cards.refresh")}
                </Button>
              ) : null}
              {hasCode(it) ? (
                <Button variant="neutral" className="max-md:hidden" onClick={() => setTill(true)}>
                  <ScanBarcode aria-hidden />
                  {t("wallet.cards.showAtTill")}
                </Button>
              ) : null}
              {canOpen(it) ? (
                <Button onClick={() => ops.open(it.id)}>
                  <Smartphone aria-hidden />
                  {t("wallet.open.inApp")}
                </Button>
              ) : null}
              <SecretCode it={it} ops={ops} label={t("wallet.secret.reveal")} />
            </div>
          </div>
        </div>
        <SectionHead title={t("wallet.offers.title")}>
          {todo.length > 0 ? (
            <Button size="sm" variant="agent" onClick={() => onActivate(todo)}>
              <Bot aria-hidden />
              {t("wallet.offers.activateAll", { count: todo.length })}
            </Button>
          ) : null}
        </SectionHead>
        {list.length === 0 ? (
          <Empty
            icon={<Gift />}
            title={t("wallet.offers.empty.title")}
            description={t("wallet.offers.empty.description")}
          />
        ) : (
          <>
            <div role="group" aria-label={t("wallet.offers.filter.label")} className="flex min-w-0 flex-wrap gap-1.5">
              {offerFilters(list).map((k) => (
                <Chip key={k} pressed={filter === k} count={filterOffers(list, k).length} onClick={() => setFilter(k)}>
                  {k === "all" ? t("wallet.offers.filter.all") : t(`wallet.offers.filter.${k}`)}
                </Chip>
              ))}
            </div>
            {shown.length === 0 ? (
              <Empty
                icon={<Gift />}
                title={t("wallet.offers.filteredEmpty.title")}
                description={t("wallet.offers.filteredEmpty.description")}
              />
            ) : (
              <div className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(min(13.75rem,100%),1fr))] gap-3">
                {shown.map((o) => (
                  <OfferCard
                    {...kitProps.offerCard}
                    key={o.id}
                    offer={o}
                    onActivate={(id) => onActivate([id])}
                    onOpen={setOpenId}
                  />
                ))}
              </div>
            )}
          </>
        )}
        <SectionHead title={t("wallet.history.title")} />
        <DataTable
          {...kitProps.dataTable}
          label={t("wallet.history.label", { name: it.title })}
          columns={historyColumns}
          rows={tx}
          getRowId={(r) => String(r.id)}
          layout={narrow ? "auto" : "table"}
          empty={<p className="text-sm text-muted-foreground">{t("wallet.history.empty")}</p>}
        />
        <OfferDialog
          {...kitProps.offerDialog}
          offer={open}
          onClose={() => setOpenId(null)}
          onActivate={(id) => onActivate([id])}
          onRedeem={openItem && has(openItem, "redeem") ? () => ops.act(openItem, "redeem") : undefined}
          onOpenInApp={openItem && canOpen(openItem) ? (id) => ops.open(id) : undefined}
          onCopy={ops.copy}
        />
        <Dialog open={till} onOpenChange={setTill}>
          <DialogContent
            {...kitProps.dialogContent}
            data-full=""
            data-look="milk"
            data-scheme="light"
            title={it.app || it.title}
            description={[it.balance, it.unit].filter(Boolean).join(" ") || undefined}
            footer={
              <Button variant="neutral" onClick={() => setTill(false)}>
                {t("common.action.done")}
              </Button>
            }
            className="bg-paper text-paper-foreground max-md:inset-0 max-md:m-0 max-md:h-full max-md:max-h-none max-md:w-full max-md:max-w-none max-md:rounded-none max-md:[&_[data-slot=dialog-body]]:flex-1"
          >
            <div className="grid h-full min-w-0 content-center gap-6 py-6">
              <div className="grid min-w-0 gap-3 [&_[data-slot=widget-code]_svg]:max-h-[50dvh] [&_[data-slot=widget-code]_svg]:w-full">
                <CodeView it={it} label={t("wallet.cards.face.barcode")} />
              </div>
              {printedNumber(it) ? (
                <p className="text-center text-sm text-muted-foreground">{t("wallet.till.hint")}</p>
              ) : null}
            </div>
          </DialogContent>
        </Dialog>
      </Pane>
      {hasCode(it) ? (
        <Dock>
          <Button variant="neutral" onClick={() => setTill(true)}>
            <ScanBarcode aria-hidden />
            {t("wallet.cards.showAtTill")}
          </Button>
        </Dock>
      ) : null}
    </>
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
