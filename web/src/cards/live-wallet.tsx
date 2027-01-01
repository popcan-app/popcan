import { useMemo } from "react"
import { walletList } from "../api/api.gen"
import { t } from "../i18n"
import { useQuery } from "../lib/use-query"
import { useWalletChanges } from "../pages/wallet-changes"
import { listAll } from "../pages/wallet-model"
import type { CardProps } from "./card-props"
import { WalletCard } from "./wallet"
import { hasCards, renewed } from "./wallet-card-model"

function LiveWallet(props: CardProps) {
  const now = useQuery("wallet-list:card:all", () =>
    listAll((cursor) => walletList({ kind: "card", limit: 200, cursor })),
  )
  useWalletChanges(now.reload)
  const items = now.data?.items
  const { data, gone } = useMemo(
    () => (items ? renewed(props.data, items) : { data: props.data, gone: false }),
    [items, props.data],
  )
  return gone ? (
    <p role="status" className="p-3.5 text-sm text-muted-foreground">
      {t("cards.wallet.gone")}
    </p>
  ) : (
    <WalletCard {...props} data={data} />
  )
}

/** In the panel's chat loyalty cards follow the Wallet. */
export function OwnWallet(props: CardProps) {
  return hasCards(props.data) ? <LiveWallet {...props} /> : <WalletCard {...props} />
}
