import { Button, ParcelCard } from "@popcan/ui"
import { walletParcel } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { shortDate } from "../lib/format"
import { navigate } from "../lib/router"
import { useQuery } from "../lib/use-query"
import { parcelSource } from "./wallet-model"

export function WalletParcelCard({ messageId }: { messageId: string }) {
  const source = parcelSource(messageId)
  const q = useQuery(`wallet-parcel:${source ?? ""}`, () =>
    source ? walletParcel({ source }).catch(() => undefined) : Promise.resolve(undefined),
  )
  const p = q.data
  if (!p) return null
  return (
    <ParcelCard
      {...kitProps.parcelCard}
      carrier={p.carrier || p.title}
      trackingId={p.tracking ?? ""}
      steps={p.steps.map((label, i) => ({ id: String(i), label }))}
      currentStep={Math.min(p.step, Math.max(p.steps.length - 1, 0))}
      status={p.status}
      eta={p.eta ? t("wallet.parcel.eta", { date: shortDate(p.eta) }) : undefined}
      actions={
        <Button size="sm" onClick={() => navigate(`/wallet?item=${encodeURIComponent(p.itemId)}`)}>
          {t("wallet.parcel.open")}
        </Button>
      }
    />
  )
}
