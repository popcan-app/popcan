import { LoyaltyCardFace, StepTrack } from "@popcan/ui"
import { useMemo } from "react"
import { t, type MessageKey } from "../i18n"
import { shortDate } from "../lib/format"
import { AsOf, CardLink } from "./card-link"
import type { CardProps } from "./card-props"
import { Unreadable } from "./unreadable"
import { pictureOf, readWallet, type WalletCardItem } from "./wallet-card-model"

const kinds: Record<WalletCardItem["kind"], MessageKey> = {
  card: "wallet.kind.card",
  giftcard: "wallet.kind.giftcard",
  offer: "wallet.kind.offer",
  order: "wallet.kind.order",
  pass: "wallet.kind.pass",
  promo: "wallet.kind.promo",
  receipt: "wallet.kind.receipt",
  subscription: "wallet.kind.subscription",
  ticket: "wallet.kind.ticket",
}

const stampsLabel = (have: number, of: number) => t("ui.loyaltyCardFace.stampsLabel", { have, of })

function Item({ it, src, readAt }: { it: WalletCardItem; src?: string; readAt: number }) {
  const late = it.deadline > 0 && it.deadline < readAt
  return (
    <li className="grid min-w-0 content-start gap-2">
      <LoyaltyCardFace
        card={{ ...it.face, logo: src && <img src={src} alt="" className="size-full object-cover" /> }}
        bars={it.code.bars}
        modules={it.code.modules}
        codeLabel={t("ui.loyaltyCardFace.codeLabel")}
        stampsLabel={stampsLabel}
        className={it.code.bars || it.code.modules ? "aspect-auto min-h-52" : "aspect-auto min-h-32"}
      />
      <p className="flex min-w-0 flex-wrap gap-x-2 text-xs text-muted-foreground">
        <span>{t(kinds[it.kind])}</span>
        {it.deadline > 0 && (
          <span className={late ? "text-danger" : undefined}>
            {t("wallet.deadline", { date: shortDate(it.deadline) })}
          </span>
        )}
      </p>
      {it.steps.length > 0 && (
        <StepTrack
          steps={it.steps.map((label, i) => ({ id: String(i), label }))}
          current={it.step}
          complete={it.done}
          label={t("ui.stepTrack.label")}
          doneLabel={t("ui.stepTrack.doneLabel")}
        />
      )}
      {it.lines.map((line) => (
        <p key={line} dir="auto" className="min-w-0 text-sm [overflow-wrap:anywhere]">
          {line}
        </p>
      ))}
      {it.fields.length > 0 && (
        <dl className="grid min-w-0 gap-1 text-sm">
          {it.fields.map((f) => (
            <div key={f.id} className="flex min-w-0 flex-wrap justify-between gap-x-3">
              <dt dir="auto" className="min-w-0 text-muted-foreground [overflow-wrap:anywhere]">
                {f.label}
              </dt>
              <dd dir="auto" className="min-w-0 [overflow-wrap:anywhere]">
                {f.value}
              </dd>
            </div>
          ))}
        </dl>
      )}
      {it.inPopcan && <p className="text-xs text-muted-foreground">{t("cards.wallet.inPopcan")}</p>}
    </li>
  )
}

/** Wallet items as the Wallet draws them, to look at only. */
export function WalletCard({ data, images, open, panel = false }: CardProps) {
  const read = useMemo(() => readWallet(data), [data])
  if (!read) return <Unreadable />
  const left = read.total - read.items.length
  return (
    <section className="grid min-w-0 gap-3 p-3" aria-label={t("cards.wallet.title")}>
      {read.saved && (
        <p className="text-sm font-medium">
          {read.saved === "added" ? t("cards.wallet.added") : t("cards.wallet.updated")}
        </p>
      )}
      {read.items.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t("cards.wallet.empty")}</p>
      ) : (
        <ul className="grid min-w-0 items-start gap-5 sm:grid-cols-2">
          {read.items.map((it) => (
            <Item key={it.id} it={it} src={pictureOf(it, images, panel)} readAt={read.readAt} />
          ))}
        </ul>
      )}
      {(left > 0 || read.more) && (
        <p className="text-sm text-muted-foreground">
          {left > 0 && !read.more ? t("cards.wallet.left", { count: left }) : t("cards.wallet.more")}
        </p>
      )}
      <CardLink link={read.link} open={open} panel={panel}>
        {t("cards.open")}
      </CardLink>
      <AsOf at={read.readAt} />
    </section>
  )
}
