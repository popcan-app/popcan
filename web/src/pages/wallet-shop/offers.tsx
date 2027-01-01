import {
  Button,
  ChallengeRow,
  ChipGroup,
  CouponTile,
  Empty,
  Input,
  LoadError,
  OfferSheet,
  OfferTile,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from "@popcan/ui"
import { Search } from "lucide-react"
import { useEffect, useEffectEvent, useRef, useState, type ReactNode, type Ref } from "react"
import { walletOffers, type WalletItem, type WalletOffer, type WalletOffers } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { mediaSrc } from "../../lib/media"
import { H2 } from "../../lib/page-parts"
import { navigate, useLocation } from "../../lib/router"
import { useDebounced } from "../../lib/use-debounced"
import { useNarrow } from "../../lib/use-narrow"
import { useQuery } from "../../lib/use-query"
import { useWalletChanges } from "../wallet-changes"
import {
  FEW_OFFERS,
  filtersOf,
  offerSorts,
  shownType,
  toChallenge,
  toCoupon,
  toTile,
  withFilters,
  type Around,
  type OfferFilters,
  type OfferType,
} from "./model"

const NEXT = 48
const FIRST = 12
const FIRST_NARROW = 6

export const couponGrid = "grid min-w-0 grid-cols-[repeat(auto-fill,minmax(min(15rem,100%),1fr))] gap-3.5"
const readyGrid = "grid min-w-0 gap-3.5 @xl:grid-cols-2 @5xl:grid-cols-4"
const tileGrid = "grid min-w-0 grid-cols-2 gap-3 @xl:grid-cols-3 @xl:gap-3.5 @3xl:grid-cols-4"

type Ask = Parameters<typeof walletOffers>[0]

interface Draw {
  around: Around
  onOpen: (o: WalletOffer) => void
  onTurnOn: (ids: string[]) => void
}

/** What the page asks the server for, and the first answer, which also counts. */
export function useShopOffers(card: string) {
  const narrow = useNarrow()
  const filters = filtersOf(useLocation())
  const first = narrow ? FIRST_NARROW : FIRST
  const [kept, setKept] = useState<WalletOffers>()
  const type = shownType(filters.type, kept?.types)
  const ask: Ask = {
    id: card,
    type,
    category: (type === "product" && filters.category) || undefined,
    q: filters.q || undefined,
    sort: filters.sort,
  }
  const q = useQuery(`wallet-offers:${JSON.stringify(ask)}:${first}`, () => walletOffers({ ...ask, limit: first }))
  useWalletChanges(q.reload)
  if (q.data && q.data !== kept) setKept(q.data)
  return { ask, type, filters, first, answer: q.data ?? kept, error: q.error, loading: q.loading, reload: q.reload }
}

type Shop = ReturnType<typeof useShopOffers>

function Tile({ offer, type, draw }: { offer: WalletOffer; type: OfferType; draw: Draw }) {
  const open = () => draw.onOpen(offer)
  if (type === "coupon" || type === "ticket")
    return (
      <CouponTile
        {...kitProps.couponTile}
        className="h-full"
        coupon={toCoupon(offer, draw.around)}
        onOpen={open}
        onTurnOn={(id) => draw.onTurnOn([id])}
      />
    )
  if (type === "challenge")
    return <ChallengeRow {...kitProps.challengeRow} challenge={toChallenge(offer, draw.around)} onOpen={open} />
  return <OfferTile {...kitProps.offerTile} offer={toTile(offer, draw.around)} onClick={open} />
}

function Tiles({ items, type, draw }: { items: readonly WalletOffer[]; type: OfferType; draw: Draw }) {
  return items.map((o) => (
    <li key={o.id} className="min-w-0">
      <Tile offer={o} type={type} draw={draw} />
    </li>
  ))
}

function NextPage({
  ask,
  offset,
  type,
  draw,
  onRead,
}: {
  ask: Ask
  offset: number
  type: OfferType
  draw: Draw
  onRead: (offset: number) => void
}) {
  const q = useQuery(`wallet-offers:${JSON.stringify(ask)}:${offset}+`, () =>
    walletOffers({ ...ask, offset, limit: NEXT }),
  )
  useWalletChanges(q.reload)
  const read = q.data !== undefined || q.error !== undefined
  const tell = useEffectEvent(() => onRead(offset))
  useEffect(() => {
    if (read) tell()
  }, [read])
  return q.data ? <Tiles items={q.data.items} type={type} draw={draw} /> : null
}

/** The list grows by a press; after it also while the end comes near. */
function Grown({ shop, answer, draw }: { shop: Shop; answer: WalletOffers; draw: Draw }) {
  const [pages, setPages] = useState(0)
  const [read, setRead] = useState(0)
  const list = useRef<HTMLUListElement>(null)
  const more = useRef<HTMLButtonElement>(null)
  const pressed = useRef<number>(undefined)
  const { type, ask, first } = shop
  const shown = Math.min(answer.total, first + read * NEXT)
  const left = first + pages * NEXT < answer.total
  const grow = useEffectEvent(() => setPages((n) => n + 1))
  const settled = read === pages
  useEffect(() => {
    const end = more.current
    if (!end || pages === 0 || !settled || typeof IntersectionObserver === "undefined") return undefined
    const watch = new IntersectionObserver((seen) => seen.some((e) => e.isIntersecting) && grow(), {
      rootMargin: "0px 0px 600px 0px",
    })
    watch.observe(end)
    return () => watch.disconnect()
  }, [pages, settled])
  const onRead = (offset: number) => {
    setRead((n) => Math.max(n, (offset - first) / NEXT + 1))
    if (pressed.current !== offset) return
    pressed.current = undefined
    list.current?.children[offset]?.querySelector<HTMLElement>("button")?.focus({ preventScroll: true })
  }
  return (
    <>
      <ul
        ref={list}
        aria-busy={shop.loading || undefined}
        className={
          type === "challenge"
            ? "min-w-0 divide-y divide-border border-y border-border"
            : type === "coupon" || type === "ticket"
              ? couponGrid
              : tileGrid
        }
      >
        <Tiles items={answer.items} type={type} draw={draw} />
        {Array.from({ length: pages }, (_, i) => (
          <NextPage
            key={first + i * NEXT}
            ask={ask}
            offset={first + i * NEXT}
            type={type}
            draw={draw}
            onRead={onRead}
          />
        ))}
      </ul>
      {answer.total > first && (
        <div className="flex min-w-0 flex-wrap items-center justify-center gap-3 pt-1.5">
          {(left || !settled) && (
            <Button
              ref={more}
              className="max-md:min-h-11"
              loading={!settled}
              onClick={() => {
                pressed.current = first + pages * NEXT
                setPages((n) => n + 1)
              }}
            >
              {t("wallet.shop.offers.more")}
            </Button>
          )}
          <span role="status" className="text-xs text-muted-foreground tabular-nums">
            {t("wallet.shop.offers.shown", { shown, total: answer.total })}
          </span>
        </div>
      )}
    </>
  )
}

function SearchOffers({ start, onSearch }: { start: string; onSearch: (q: string) => void }) {
  const [typed, setTyped] = useState(start)
  const find = useDebounced((text: string) => onSearch(text.trim()), 250)
  return (
    <Input
      type="search"
      value={typed}
      maxLength={200}
      placeholder={t("wallet.shop.offers.search")}
      aria-label={t("wallet.shop.offers.search")}
      className="w-52.5 max-md:min-h-11 max-md:w-full max-md:text-base"
      onChange={(e) => {
        setTyped(e.target.value)
        find(e.target.value)
      }}
    />
  )
}

const sortItems = () => offerSorts.map((id) => ({ id, label: t(`wallet.shop.sort.${id}`) }))

export function ShopOffers({
  it,
  shop,
  draw,
  sheet,
  onSheet,
  ref,
}: {
  it: WalletItem
  shop: Shop
  draw: Draw
  sheet: boolean
  onSheet: (open: boolean) => void
  ref: Ref<HTMLElement>
}) {
  const narrow = useNarrow()
  const location = useLocation()
  const [cleared, setCleared] = useState(0)
  const line = useRef<HTMLParagraphElement>(null)
  const chose = useRef(false)
  const { answer, type, filters } = shop
  const set = (change: Partial<OfferFilters>) => navigate(withFilters(location, change), true)
  const many = (answer?.all ?? 0) >= FEW_OFFERS
  const categories = it.data.categories ?? []
  const products = answer?.types.find((x) => x.id === "product")?.count ?? 0
  const counted = (answer?.categories ?? []).flatMap((c) => {
    const known = categories.find((k) => k.id === c.id)
    return known ? [{ ...known, count: c.count }] : []
  })
  const sorted = type === "product" && counted.length > 0
  const choose = (change: Partial<OfferFilters>) => {
    chose.current = true
    set(change)
  }
  const what =
    type === "product"
      ? (categories.find((c) => c.id === filters.category)?.name ?? t("wallet.shop.offers.allProducts"))
      : t(`wallet.shop.type.${type}`)
  const body = (found: WalletOffers): ReactNode => (
    <div className="grid min-w-0 gap-3">
      {sorted && !narrow && many && (
        <ChipGroup
          label={t("wallet.shop.offer.category")}
          className="[&_[data-slot=chip]]:min-h-8 [&_[data-slot=chip]]:px-3 [&_[data-slot=chip]]:text-sm"
          value={filters.category}
          onValueChange={(category) => set({ category })}
          items={[
            { value: "", label: t("wallet.shop.offers.all"), count: products },
            ...counted.map((c) => ({ value: c.id, label: c.name, count: c.count })),
          ]}
        />
      )}
      {narrow && many && (
        <p ref={line} tabIndex={-1} className="scroll-mt-16 text-xs text-muted-foreground outline-hidden">
          {t("wallet.shop.offers.line", { what, sort: t(`wallet.shop.sorted.${filters.sort}`) })}
        </p>
      )}
      {found.total === 0 ? (
        <Empty
          role="status"
          icon={<Search />}
          title={t("wallet.shop.offers.nothing")}
          action={
            <Button
              className="max-md:min-h-11"
              onClick={() => {
                setCleared((n) => n + 1)
                set({ q: "", category: "" })
              }}
            >
              {t("wallet.shop.offers.clear")}
            </Button>
          }
        />
      ) : (
        <Grown key={JSON.stringify(shop.ask)} shop={shop} answer={found} draw={draw} />
      )}
    </div>
  )
  return (
    <section
      ref={ref}
      tabIndex={-1}
      aria-label={t("wallet.shop.offers.title")}
      className="grid min-w-0 scroll-mt-4 content-start gap-3 outline-hidden"
    >
      <H2
        className="flex-wrap"
        end={
          many ? (
            <div className="flex min-w-0 flex-wrap items-center gap-2 max-md:w-full">
              <SearchOffers key={cleared} start={filters.q} onSearch={(q) => set({ q })} />
              {!narrow && (
                <Select value={filters.sort} onValueChange={(v) => set({ sort: offerSorts.find((s) => s === v) })}>
                  <SelectTrigger
                    start={t("wallet.shop.sort.label")}
                    aria-label={t("wallet.shop.sort.label")}
                    className="w-auto"
                  />
                  <SelectContent>
                    {sortItems().map((s) => (
                      <SelectItem key={s.id} value={s.id}>
                        {s.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              )}
            </div>
          ) : undefined
        }
      >
        {t("wallet.shop.offers.title")}{" "}
        {answer && answer.all > 0 && (
          <span className="font-normal text-muted-foreground tabular-nums">{answer.all}</span>
        )}
      </H2>
      {shop.error && !answer ? (
        <LoadError {...kitProps.loadError} title={t("wallet.shop.offers.failed")} onRetry={shop.reload} />
      ) : !answer ? null : answer.all === 0 ? (
        <p className="text-sm text-muted-foreground">{t("wallet.shop.offers.empty")}</p>
      ) : answer.types.length > 1 ? (
        <Tabs
          value={type}
          onValueChange={(v) => set({ type: shownType(undefined, [{ id: v, count: 1 }]), category: "" })}
        >
          <TabsList aria-label={t("wallet.shop.offers.kinds")}>
            {answer.types.flatMap(({ id, count }) => {
              const known = shownType(undefined, [{ id, count }])
              return known === id ? (
                <TabsTrigger key={id} value={id} className="min-h-8 px-3 max-md:min-h-11">
                  {t(`wallet.shop.type.${known}`)} <span className="font-normal tabular-nums">{count}</span>
                </TabsTrigger>
              ) : (
                []
              )
            })}
          </TabsList>
          <TabsContent value={type}>{body(answer)}</TabsContent>
        </Tabs>
      ) : (
        body(answer)
      )}
      {many && (
        <OfferSheet
          {...kitProps.offerSheet}
          open={sheet}
          onOpenChange={onSheet}
          sorts={sortItems()}
          sort={filters.sort}
          onSort={(id) => choose({ sort: offerSorts.find((s) => s === id) })}
          category={filters.category}
          categories={
            sorted
              ? [
                  { id: "", name: t("wallet.shop.offers.allProducts"), count: products },
                  ...counted.map((c) => ({ id: c.id, name: c.name, count: c.count, image: mediaSrc(c.image) })),
                ]
              : undefined
          }
          onCategory={(category) => choose({ category })}
          onCloseAutoFocus={(e) => {
            if (!chose.current || !line.current) return
            chose.current = false
            e.preventDefault()
            line.current.focus({ preventScroll: true })
            line.current.scrollIntoView({ block: "start" })
          }}
        />
      )}
    </section>
  )
}

const READY_MOST = 100
const READY_FEW = 4

async function toTurnOn(card: string): Promise<string[]> {
  const page = (offset: number) => walletOffers({ id: card, ready: true, offset, limit: READY_MOST })
  const first = await page(0)
  const offsets = Array.from({ length: Math.ceil(first.canTurnOn / READY_MOST) }, (_, i) => i * READY_MOST)
  const rest = await Promise.all(offsets.slice(1).map(page))
  return [first, ...rest].flatMap((p) => p.items.filter((o) => o.canTurnOn).map((o) => o.id))
}

export function ReadyOffers({ card, draw }: { card: string; draw: Draw }) {
  const [all, setAll] = useState(false)
  const limit = all ? READY_MOST : READY_FEW
  const q = useQuery(`wallet-ready:${card}:${limit}`, () => walletOffers({ id: card, ready: true, limit }))
  useWalletChanges(q.reload)
  const [kept, setKept] = useState(q.data)
  if (q.data && q.data !== kept) setKept(q.data)
  const answer = q.data ?? kept
  const narrow = useNarrow()
  if (!answer || answer.ready === 0) return null
  const waiting = answer.canTurnOn > 1
  const turnOn = waiting && (
    <Button
      variant="agent"
      className="max-md:min-h-11 max-md:w-full"
      onClick={() => {
        toTurnOn(card).then(draw.onTurnOn, () => q.reload())
      }}
    >
      {t("wallet.shop.ready.turnOnAll", { count: answer.canTurnOn })}
    </Button>
  )
  return (
    <section aria-label={t("wallet.shop.ready.title")} className="grid min-w-0 content-start gap-3">
      <H2
        className="flex-wrap"
        end={
          <span className="flex min-w-0 flex-wrap items-center gap-2">
            {!narrow && turnOn}
            {answer.ready > READY_FEW && (
              <Button variant="ghost" className="max-md:min-h-11" aria-expanded={all} onClick={() => setAll(!all)}>
                {t(all ? "wallet.shop.ready.showLess" : "wallet.shop.ready.showAll")}
              </Button>
            )}
          </span>
        }
      >
        {t("wallet.shop.ready.title")}{" "}
        <span className="font-normal text-muted-foreground tabular-nums">{answer.ready}</span>
      </H2>
      <ul
        className={
          narrow && !all
            ? "-mx-4 grid min-w-0 auto-cols-[17.25rem] grid-flow-col gap-3 overflow-x-auto px-4 py-1 [scrollbar-width:none]"
            : all
              ? couponGrid
              : readyGrid
        }
      >
        <Tiles items={answer.items} type="coupon" draw={draw} />
      </ul>
      {narrow && turnOn}
    </section>
  )
}
