import { Callout, Empty, LoadError, OfferCard, OfferDialog, SectionHeading } from "@popcan/ui"
import { Gift, TriangleExclamationPoint } from "lucide-react"
import { useMemo, useState } from "react"
import { walletAct, walletList, walletOpen } from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { copy } from "../lib/act"
import { useQuery } from "../lib/use-query"
import { useWalletChanges } from "./wallet-changes"
import { canOpen, listAll, offersByCard } from "./wallet-model"
import { fullOffer } from "./wallet-views"

const warnIcon = <TriangleExclamationPoint />

function failure(e: unknown): string {
  if (e instanceof ApiError && e.status === 403) return t("wallet.action.unapproved")
  if (e instanceof ApiError && e.status === 409) return t("wallet.action.busy")
  if (e instanceof ApiError && e.status === 503) return t("wallet.action.unavailable")
  return e instanceof Error && e.message ? e.message : t("app.error")
}

export function AllOffers({ onChanged }: { onChanged: () => void }) {
  const cards = useQuery("wallet-list:card:offers", () =>
    listAll((cursor) => walletList({ kind: "card", limit: 200, cursor })),
  )
  const offers = useQuery("wallet-list:offer:all", () =>
    listAll((cursor) => walletList({ kind: "offer", live: true, limit: 200, cursor })),
  )
  useWalletChanges(() => {
    cards.reload()
    offers.reload()
  })
  const [running, setRunning] = useState<ReadonlySet<string>>(new Set())
  const [openId, setOpenId] = useState<string | null>(null)
  const [error, setError] = useState<string>()
  const groups = useMemo(
    () => offersByCard(cards.data?.items ?? [], offers.data?.items ?? []),
    [cards.data, offers.data],
  )
  const openGroup = groups.find((g) => g.offers.some((o) => o.id === openId))
  const openItem = openGroup?.offers.find((o) => o.id === openId)
  const open = openItem ? fullOffer(openItem, running, openGroup?.card) : null
  const settle = (id: string) =>
    setRunning((r) => {
      const next = new Set(r)
      next.delete(id)
      return next
    })
  const activate = (id: string) => {
    setError(undefined)
    setRunning((r) => new Set([...r, id]))
    walletAct({ id }, { action: "activate" }).then(
      () => {
        offers.reload()
        onChanged()
      },
      (e: unknown) => {
        settle(id)
        setError(failure(e))
      },
    )
  }
  const openInApp = (id: string) => {
    setError(undefined)
    walletOpen({ id }).catch((e: unknown) => setError(failure(e)))
  }
  if ((cards.error && !cards.data) || (offers.error && !offers.data))
    return (
      <LoadError
        {...kitProps.loadError}
        onRetry={() => {
          cards.reload()
          offers.reload()
        }}
      />
    )
  if (!cards.data || !offers.data) return null
  return (
    <div className="grid max-w-240 min-w-0 content-start gap-4 p-5">
      {error ? <Callout tone="danger" icon={warnIcon} title={error} /> : null}
      {groups.length === 0 ? (
        <Empty
          icon={<Gift />}
          title={t("wallet.offers.all.empty.title")}
          description={t("wallet.offers.all.empty.description")}
        />
      ) : (
        groups.map(({ card, offers: list }) => (
          <section
            key={card.id}
            aria-label={t("wallet.offers.all.label", { card: card.app || card.title })}
            className="grid min-w-0 gap-3"
          >
            <SectionHeading title={card.app || card.title} as="h2" variant="title" className="px-0" />
            <div className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(min(13.75rem,100%),1fr))] gap-3">
              {list.map((o) => (
                <OfferCard
                  {...kitProps.offerCard}
                  key={o.id}
                  offer={fullOffer(o, running, card)}
                  onActivate={activate}
                  onOpen={setOpenId}
                />
              ))}
            </div>
          </section>
        ))
      )}
      <OfferDialog
        {...kitProps.offerDialog}
        offer={open}
        onClose={() => setOpenId(null)}
        onActivate={activate}
        onOpenInApp={openItem && canOpen(openItem) ? openInApp : undefined}
        onCopy={(code) => copy(code)}
      />
    </div>
  )
}
