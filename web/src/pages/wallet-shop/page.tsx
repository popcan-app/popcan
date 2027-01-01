import {
  Button,
  DataTable,
  Dialog,
  DialogContent,
  LoyaltyCardFace,
  Meter,
  OfferDialog,
  type DataTableColumn,
} from "@popcan/ui"
import { RefreshCw, ScanBarcode, Smartphone } from "lucide-react"
import { useEffect, useMemo, useState } from "react"
import { walletGet, type WalletItem, type WalletOffer, type WalletTx } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { shortDate, when } from "../../lib/format"
import { Dock, H2 } from "../../lib/page-parts"
import { useNarrow } from "../../lib/use-narrow"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { useWalletChanges } from "../wallet-changes"
import { canOpen, faceCode, has, hasCode, logoSrc, printedNumber, toLoyaltyCard } from "../wallet-model"
import { CodeView, SecretCode, type Ops } from "../wallet-views"
import { factsOf, FEW_OFFERS, toDetail, type Around } from "./model"
import { ReadyOffers, ShopOffers, useShopOffers } from "./offers"
import { LastPurchases } from "./purchases"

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

function History({ it, tx }: { it: WalletItem; tx: readonly WalletTx[] }) {
  const narrow = useNarrow()
  return (
    <section aria-label={t("wallet.history.title")} className="grid min-w-0 content-start gap-3">
      <H2>{t("wallet.history.title")}</H2>
      <DataTable
        {...kitProps.dataTable}
        label={t("wallet.history.label", { name: it.title })}
        columns={historyColumns}
        rows={tx}
        getRowId={(r) => String(r.id)}
        layout={narrow ? "auto" : "table"}
      />
    </section>
  )
}

function Face({ it }: { it: WalletItem }) {
  const logo = logoSrc(it)
  const card = useMemo(
    () => ({
      ...toLoyaltyCard(it),
      note: undefined,
      unit: [it.unit, it.balanceValue].filter(Boolean).join(", ") || undefined,
      logo: logo ? (
        <img src={logo} alt={t("wallet.cards.logo", { name: it.app || it.title })} className="size-full object-cover" />
      ) : undefined,
    }),
    [it, logo],
  )
  const code = useMemo(() => faceCode(it), [it])
  return (
    <LoyaltyCardFace
      {...kitProps.loyaltyCardFace}
      card={card}
      bars={code.bars}
      modules={code.modules}
      className="aspect-auto max-w-100 gap-6 max-md:max-w-none [&_[data-slot=wallet-face-top]>span:first-child]:size-10"
    />
  )
}

function Facts({ it, ops, onTill }: { it: WalletItem; ops: Ops; onTill: () => void }) {
  const d = it.data
  const facts = factsOf(it)
  return (
    <div className="grid min-w-0 content-start gap-3.5">
      {d.progress ? (
        <div className="grid min-w-0 gap-1 text-sm">
          <span className="text-muted-foreground">
            {t(d.stamps ? "wallet.cards.reward.label" : "wallet.cards.tier.label")}
          </span>
          <b className="font-semibold [overflow-wrap:anywhere]" dir="auto">
            {d.tierNext || d.tier}
          </b>
          <Meter
            value={d.progress}
            label={t(d.stamps ? "wallet.cards.reward.progress" : "wallet.cards.tier.progress")}
            tone="ok"
          />
        </div>
      ) : null}
      {d.note ? (
        <p
          dir="auto"
          className="min-w-0 rounded-xl bg-warn-soft px-3.5 py-2.75 text-sm whitespace-pre-line text-foreground [overflow-wrap:anywhere]"
        >
          {d.note}
        </p>
      ) : null}
      {facts.length > 0 && (
        <dl className="grid min-w-0 gap-1.5 text-sm">
          {facts.map((f) => (
            <div key={f.label} className="flex min-w-0 justify-between gap-4">
              <dt dir="auto" className="min-w-0 text-muted-foreground [overflow-wrap:anywhere]">
                {f.label}
              </dt>
              <dd dir="auto" className="min-w-0 text-end font-semibold tabular-nums [overflow-wrap:anywhere]">
                {f.value}
              </dd>
            </div>
          ))}
        </dl>
      )}
      <div className="flex min-w-0 flex-wrap items-center gap-2 max-md:[&_[data-slot=button]]:min-h-11">
        {hasCode(it) ? (
          <Button variant="neutral" className="max-md:hidden" onClick={onTill}>
            <ScanBarcode aria-hidden />
            {t("wallet.cards.showAtTill")}
          </Button>
        ) : null}
        {has(it, "refresh") ? (
          <Button onClick={() => ops.act(it, "refresh")}>
            <RefreshCw aria-hidden />
            {t("wallet.cards.refresh")}
          </Button>
        ) : null}
        {canOpen(it) ? (
          <Button onClick={() => ops.open(it.id)}>
            <Smartphone aria-hidden />
            {t("wallet.open.inApp")}
          </Button>
        ) : null}
        <SecretCode it={it} ops={ops} label={t("wallet.secret.reveal")} />
        <span className="text-xs text-muted-foreground tabular-nums">
          {t("wallet.shop.updated", { time: when(it.updatedAt, ops.now) })}
        </span>
      </div>
    </div>
  )
}

export function Till({
  it,
  open,
  onOpenChange,
}: {
  it: WalletItem
  open: boolean
  onOpenChange: (o: boolean) => void
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        {...kitProps.dialogContent}
        data-full=""
        data-look="milk"
        data-scheme="light"
        title={it.app || it.title}
        description={[it.balance, it.unit].filter(Boolean).join(" ") || undefined}
        footer={
          <Button variant="neutral" onClick={() => onOpenChange(false)}>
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
  )
}

/** An offer opened from a tile. The tile is shown at once, the rest comes with the whole item. */
export function OpenedOffer({
  offer,
  card,
  around,
  ops,
  onTurnOn,
  onTill,
  onClose,
}: {
  offer: WalletOffer | undefined
  card: WalletItem
  around: Around
  ops: Pick<Ops, "act" | "open" | "copy">
  onTurnOn: (ids: string[]) => void
  onTill?: () => void
  onClose: () => void
}) {
  const q = useQuery(`wallet-offer:${offer?.id ?? ""}`, () =>
    offer ? walletGet({ id: offer.id }) : Promise.resolve(undefined),
  )
  useWalletChanges(q.reload)
  const full = offer && q.data?.id === offer.id ? q.data : undefined
  const now: WalletOffer | undefined = offer && {
    ...offer,
    ...(full?.data.state
      ? { state: full.data.state, canTurnOn: full.data.state === "off" && has(full, "activate") }
      : {}),
  }
  const shop = onTill !== undefined && hasCode(card)
  const detail = now ? toDetail(now, full, around, shop) : null
  return (
    <OfferDialog
      {...kitProps.offerDialog}
      offer={detail}
      onClose={onClose}
      onTurnOn={(id) => onTurnOn([id])}
      onCopy={ops.copy}
      actions={
        offer && (
          <>
            {full && has(full, "redeem") ? (
              <Button variant="primary" onClick={() => ops.act(full, "redeem")}>
                {t("wallet.shop.offer.redeem")}
              </Button>
            ) : null}
            {shop && !offer.hasCode && detail?.state !== "off" ? (
              <Button
                variant="neutral"
                onClick={() => {
                  onClose()
                  onTill?.()
                }}
              >
                {t("wallet.cards.showAtTill")}
              </Button>
            ) : null}
            {full && canOpen(full) ? <Button onClick={() => ops.open(full.id)}>{t("wallet.open.inApp")}</Button> : null}
          </>
        )
      }
    />
  )
}

/** Whether the offers have come up to the middle of the screen. */
function useAmong() {
  const [section, setSection] = useState<HTMLElement | null>(null)
  const [among, setAmong] = useState(false)
  useEffect(() => {
    if (!section || typeof IntersectionObserver === "undefined") return undefined
    const watch = new IntersectionObserver((seen) => setAmong(seen.at(-1)?.isIntersecting ?? false), {
      rootMargin: "0px 0px -50% 0px",
    })
    watch.observe(section)
    return () => watch.disconnect()
  }, [section])
  return { section, setSection, among }
}

export function ShopCard({
  it,
  tx,
  running,
  onTurnOn,
  ops,
}: {
  it: WalletItem
  tx: readonly WalletTx[]
  running: ReadonlySet<string>
  onTurnOn: (ids: string[]) => void
  ops: Ops
}) {
  const narrow = useNarrow()
  const shop = useShopOffers(it.id)
  const [till, setTill] = useState(false)
  const [opened, setOpened] = useState<WalletOffer>()
  const [sheet, setSheet] = useState(false)
  const { section, setSection, among } = useAmong()
  const now = useNow(30_000)
  const categories = it.data.categories
  const around = useMemo<Around>(
    () => ({ categories: categories ?? [], running, now: Math.floor(now / 1000) }),
    [categories, running, now],
  )
  const draw = { around, onOpen: setOpened, onTurnOn }
  const purchases = it.table?.inline ? it.table : undefined
  const all = shop.answer?.all ?? 0
  const facts = <Facts it={it} ops={ops} onTill={() => setTill(true)} />
  const second = !narrow || all === 0 ? undefined : among ? (all < FEW_OFFERS ? undefined : "filter") : "see"
  return (
    <>
      <div className="@container grid max-w-275 min-w-0 content-start gap-7.5 p-5 max-md:w-full max-md:px-4 max-md:pt-3">
        <div className="grid min-w-0 items-start gap-7 @3xl:grid-cols-[22.5rem_minmax(0,1fr)]">
          <div className="grid min-w-0 gap-3.5">
            <Face it={it} />
            {purchases && facts}
          </div>
          {purchases ? <LastPurchases table={purchases} count={narrow ? 3 : 4} /> : facts}
        </div>
        <ReadyOffers card={it.id} draw={draw} />
        <ShopOffers it={it} shop={shop} draw={draw} sheet={sheet} onSheet={setSheet} ref={setSection} />
        {!it.table && tx.length > 0 && <History it={it} tx={tx} />}
      </div>
      {second || hasCode(it) ? (
        <Dock>
          {second === "see" ? (
            <Button
              onClick={() => {
                section?.scrollIntoView({ block: "start" })
                section?.focus({ preventScroll: true })
              }}
            >
              {t("wallet.shop.offers.see", { count: all })}
            </Button>
          ) : second === "filter" ? (
            <Button aria-haspopup="dialog" onClick={() => setSheet(true)}>
              {t("wallet.shop.offers.filter")}
            </Button>
          ) : null}
          {hasCode(it) ? (
            <Button variant="neutral" onClick={() => setTill(true)}>
              <ScanBarcode aria-hidden />
              {t("wallet.cards.showAtTill")}
            </Button>
          ) : null}
        </Dock>
      ) : null}
      <OpenedOffer
        offer={opened}
        card={it}
        around={around}
        ops={ops}
        onTurnOn={onTurnOn}
        onTill={() => setTill(true)}
        onClose={() => setOpened(undefined)}
      />
      <Till it={it} open={till} onOpenChange={setTill} />
    </>
  )
}
