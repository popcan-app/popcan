import { Button, Callout, CouponTile, Empty, LoadError } from "@popcan/ui"
import { ChevronRight, Gift, TriangleExclamationPoint } from "lucide-react"
import { useMemo, useState } from "react"
import {
  walletAct,
  walletList,
  walletOffers,
  walletOpen,
  type WalletItem,
  type WalletOffer,
  type WalletOffers,
} from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { copy } from "../lib/act"
import { H2 } from "../lib/page-parts"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { useWalletChanges } from "./wallet-changes"
import { listAll } from "./wallet-model"
import { toCoupon, TURNING_MS } from "./wallet-shop/model"
import { couponGrid } from "./wallet-shop/offers"
import { OpenedOffer } from "./wallet-shop/page"

const warnIcon = <TriangleExclamationPoint />
const READY = 4

function failure(e: unknown): string {
  if (e instanceof ApiError && e.status === 403) return t("wallet.action.unapproved")
  if (e instanceof ApiError && e.status === 409) return t("wallet.action.busy")
  if (e instanceof ApiError && e.status === 503) return t("wallet.action.unavailable")
  return e instanceof Error && e.message ? e.message : t("app.error")
}

interface Shop {
  card: WalletItem
  offers: WalletOffers
}

async function readShops(): Promise<Shop[]> {
  const { items } = await listAll((cursor) => walletList({ kind: "card", limit: 200, cursor }))
  const shops = await Promise.all(
    items
      .filter((c) => c.status !== "archived")
      .map(async (card) => ({ card, offers: await walletOffers({ id: card.id, ready: true, limit: READY }) })),
  )
  return shops.filter((s) => s.offers.all > 0)
}

/** What is ready at each shop; the rest of its offers are on its card. */
export function AllOffers({ onChanged, onCard }: { onChanged: () => void; onCard: (id: string) => void }) {
  const now = Math.floor(useNow(30_000) / 1000)
  const shops = useQuery("wallet-offers:shops", readShops)
  useWalletChanges(shops.reload)
  const [running, setRunning] = useState<ReadonlySet<string>>(new Set())
  const [opened, setOpened] = useState<{ offer: WalletOffer; card: WalletItem }>()
  const [error, setError] = useState<string>()
  const around = useMemo(
    () => (card: WalletItem) => ({ categories: card.data.categories ?? [], running, now }),
    [running, now],
  )
  const openedAround = useMemo(() => (opened ? around(opened.card) : undefined), [around, opened])
  const turnOn = (ids: string[]) => {
    setError(undefined)
    setRunning((r) => new Set([...r, ...ids]))
    const settle = (id: string) => setRunning((r) => new Set([...r].filter((x) => x !== id)))
    for (const id of ids)
      walletAct({ id }, { action: "activate" }).then(
        () => {
          setTimeout(() => settle(id), TURNING_MS)
          shops.reload()
          onChanged()
        },
        (e: unknown) => {
          settle(id)
          setError(failure(e))
        },
      )
  }
  const act = (it: WalletItem, action: Parameters<typeof walletAct>[1]["action"]) => {
    setError(undefined)
    walletAct({ id: it.id }, { action }).catch((e: unknown) => setError(failure(e)))
  }
  const openInApp = (id: string) => {
    setError(undefined)
    walletOpen({ id }).catch((e: unknown) => setError(failure(e)))
  }
  if (shops.error && !shops.data) return <LoadError {...kitProps.loadError} onRetry={shops.reload} />
  if (!shops.data) return null
  return (
    <div className="grid max-w-240 min-w-0 content-start gap-7 p-5 max-md:px-4">
      {error ? <Callout tone="danger" icon={warnIcon} title={error} /> : null}
      {shops.data.length === 0 ? (
        <Empty
          icon={<Gift />}
          title={t("wallet.offers.all.empty.title")}
          description={t("wallet.offers.all.empty.description")}
        />
      ) : (
        shops.data.map(({ card, offers }) => {
          const name = card.app || card.title
          return (
            <section
              key={card.id}
              aria-label={t("wallet.offers.all.label", { card: name })}
              className="grid min-w-0 gap-3"
            >
              <H2
                className="flex-wrap"
                end={
                  <Button
                    className="max-md:min-h-11"
                    aria-label={t("wallet.shop.offers.card", { card: name })}
                    onClick={() => onCard(card.id)}
                  >
                    {t("wallet.shop.offers.see", { count: offers.all })}
                    <ChevronRight aria-hidden className="rtl:-scale-x-100" />
                  </Button>
                }
              >
                <bdi>{name}</bdi>
              </H2>
              {offers.items.length > 0 && (
                <ul className={couponGrid}>
                  {offers.items.map((o) => (
                    <li key={o.id} className="min-w-0">
                      <CouponTile
                        {...kitProps.couponTile}
                        className="h-full"
                        coupon={toCoupon(o, around(card))}
                        onOpen={() => setOpened({ offer: o, card })}
                        onTurnOn={(id) => turnOn([id])}
                      />
                    </li>
                  ))}
                </ul>
              )}
            </section>
          )
        })
      )}
      {opened && openedAround && (
        <OpenedOffer
          offer={opened.offer}
          card={opened.card}
          around={openedAround}
          ops={{ act, open: openInApp, copy: (code) => copy(code) }}
          onTurnOn={turnOn}
          onClose={() => setOpened(undefined)}
        />
      )}
    </div>
  )
}
