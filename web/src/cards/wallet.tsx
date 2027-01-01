import { LoyaltyCardFace, OfferPicture, OfferRow, offerColor, ShopCardCompact, StepTrack } from "@popcan/ui"
import { useMemo, useState } from "react"
import { t, type MessageKey } from "../i18n"
import { exactCount, shortDate } from "../lib/format"
import { useNow } from "../lib/use-now"
import { AsOf, CardLink } from "./card-link"
import type { CardProps } from "./card-props"
import { Unreadable } from "./unreadable"
import { pictureOf, readWallet, type WalletCardItem, type WalletCardOffer } from "./wallet-card-model"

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

const offerKinds: Record<WalletCardOffer["type"], MessageKey | undefined> = {
  product: undefined,
  coupon: "wallet.shop.kind.coupon",
  challenge: "wallet.shop.kind.challenge",
  points: "wallet.shop.kind.points",
  ticket: "wallet.shop.kind.ticket",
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

type PictureOf = (it: { asset: string }) => string | undefined

const markOf = (o: WalletCardOffer) =>
  o.discount > 0 ? t("wallet.shop.offer.off", { percent: o.discount }) : o.badge || undefined

const colorsOf = (o: WalletCardOffer, id: string) =>
  o.color || o.paint ? { color: o.color, paint: o.paint } : { color: offerColor(id) }

function worthOf(o: WalletCardOffer): string | undefined {
  if (o.points > 0 && o.type === "challenge")
    return `${t("wallet.shop.offer.gives", { count: o.points })} ${t("wallet.shop.offer.points", { count: o.points })}`
  if (o.points > 0 && o.type === "points")
    return `${exactCount(o.points)} ${t("wallet.shop.offer.points", { count: o.points })}`
  return o.price || markOf(o)
}

function whenOf(it: WalletCardItem, ended: boolean, now: number): string | undefined {
  const { offer: o, deadline } = it
  const date = deadline > 0 ? shortDate(deadline) : ""
  if (ended) return date ? t("wallet.shop.offer.ended", { date }) : undefined
  if (it.done) return t("wallet.shop.offer.used")
  if (o.from > now) return t("wallet.shop.offer.from", { date: shortDate(o.from) })
  if (o.state === "on") return date ? t("wallet.shop.offer.onUntil", { date }) : t("wallet.shop.offer.on")
  if (!date) return undefined
  if (o.type === "ticket" && o.state !== "off") return t("wallet.shop.offer.drawn", { date })
  return t(o.state === "off" ? "wallet.shop.offer.turnOnBy" : "wallet.shop.offer.until", { date })
}

function Offer({ it, image, now }: { it: WalletCardItem; image?: string; now: number }) {
  const o = it.offer
  const ended = o.ended || (it.deadline > 0 && it.deadline < now)
  const kind = offerKinds[o.type]
  return (
    <li className="min-w-0">
      <OfferRow
        oldPriceLabel={t("ui.offerRow.oldPriceLabel")}
        offer={{
          id: it.id,
          title: it.title,
          text:
            [kind && t(kind), o.personal ? t("wallet.shop.offer.forYou") : "", o.text].filter(Boolean).join(", ") ||
            undefined,
          image,
          mark: markOf(o),
          ...colorsOf(o, it.id),
          value: worthOf(o),
          oldPrice: o.oldPrice || undefined,
          when: whenOf(it, ended, now),
          ended,
        }}
      />
    </li>
  )
}

function Shop({ it, pictureFor }: { it: WalletCardItem; pictureFor: PictureOf }) {
  const [code, setCode] = useState(false)
  const { face, counts } = it
  const logo = pictureFor(it)
  const about = counts && [
    [
      counts.ready > 0 && t("cards.wallet.ready", { count: counts.ready }),
      counts.canTurnOn > 0 && t("cards.wallet.turnOn", { count: counts.canTurnOn }),
    ],
    [
      counts.offers > 0 && t("cards.wallet.offers", { count: counts.offers }),
      counts.purchases > 0 && t("cards.wallet.purchases", { count: counts.purchases }),
    ],
  ]
  const sum = about
    ?.map((part) => part.filter(Boolean).join(", "))
    .filter(Boolean)
    .map((part) => `${part}.`)
    .join(" ")
  return (
    <li className="grid min-w-0 gap-3">
      <ShopCardCompact
        showCodeLabel={t("ui.shopCardCompact.showCodeLabel")}
        hideCodeLabel={t("ui.shopCardCompact.hideCodeLabel")}
        codeLabel={t("ui.shopCardCompact.codeLabel")}
        name={face.name}
        subtitle={[face.kind, face.tier].filter(Boolean).join(", ") || undefined}
        balance={face.balance || undefined}
        unit={[face.unit, it.worth].filter(Boolean).join(", ") || undefined}
        logo={logo && <img src={logo} alt="" className="size-full object-cover" />}
        number={face.number}
        bars={it.code.bars}
        modules={it.code.modules}
        color={face.color}
        paint={face.paint}
        codeOpen={code}
        onCodeOpenChange={setCode}
      />
      {it.strip.length > 0 && (
        <ul
          tabIndex={0}
          aria-label={t("cards.wallet.strip")}
          className="grid min-w-0 auto-cols-[7.375rem] grid-flow-col gap-2.5 overflow-x-auto text-xs [scrollbar-width:none]"
        >
          {it.strip.map((o) => (
            <li key={o.id} className="grid min-w-0 content-start gap-0.5">
              <OfferPicture
                id={o.id}
                image={pictureFor(o)}
                mark={markOf(o)}
                {...colorsOf(o, o.id)}
                className="mb-1 rounded-lg"
              />
              <span dir="auto" title={o.title} className="truncate text-sm font-medium">
                {o.title}
              </span>
              <span className="min-w-0 tabular-nums [overflow-wrap:anywhere]">
                {worthOf(o)}
                {o.oldPrice && (
                  <span className="ms-1 text-muted-foreground">
                    <span className="sr-only">{t("ui.offerRow.oldPriceLabel")} </span>
                    <s dir="auto">{o.oldPrice}</s>
                  </span>
                )}
              </span>
            </li>
          ))}
        </ul>
      )}
      {sum && <p className="text-sm tabular-nums">{sum}</p>}
      {it.lines
        .filter((line) => line !== it.worth)
        .map((line) => (
          <p key={line} dir="auto" className="min-w-0 text-sm [overflow-wrap:anywhere]">
            {line}
          </p>
        ))}
    </li>
  )
}

/** Wallet items as the Wallet draws them, to look at only. */
export function WalletCard({ data, images, open, panel = false }: CardProps) {
  const read = useMemo(() => readWallet(data), [data])
  const now = Math.floor(useNow(60_000) / 1000)
  if (!read) return <Unreadable />
  const left = read.total - read.items.length
  const pictureFor: PictureOf = (it) => pictureOf(it, images, panel)
  const shops = read.items.filter((it) => it.kind === "card")
  const offers = read.items.filter((it) => it.kind === "offer")
  const rest = read.items.filter((it) => it.kind !== "card" && it.kind !== "offer")
  const allOffers = read.shop !== undefined && offers.length > 0
  return (
    <section className="grid min-w-0 gap-3 p-3.5" aria-label={t("cards.wallet.title")}>
      {read.saved && (
        <p className="text-sm font-medium">
          {read.saved === "added" ? t("cards.wallet.added") : t("cards.wallet.updated")}
        </p>
      )}
      {read.items.length === 0 && <p className="text-sm text-muted-foreground">{t("cards.wallet.empty")}</p>}
      {shops.length > 0 && (
        <ul className="grid min-w-0 gap-5">
          {shops.map((it) => (
            <Shop key={it.id} it={it} pictureFor={pictureFor} />
          ))}
        </ul>
      )}
      {read.shop && offers.length > 0 && (
        <p className="min-w-0 text-sm font-semibold [overflow-wrap:anywhere]">
          <bdi>{[read.shop.title, read.shop.category].filter(Boolean).join(", ")}</bdi>{" "}
          <span className="font-normal text-muted-foreground tabular-nums">{exactCount(read.total)}</span>
        </p>
      )}
      {offers.length > 0 && (
        <ul className="min-w-0 divide-y divide-border">
          {offers.map((it) => (
            <Offer key={it.id} it={it} image={pictureFor(it)} now={now} />
          ))}
        </ul>
      )}
      {rest.length > 0 && (
        <ul className="grid min-w-0 items-start gap-5 sm:grid-cols-2">
          {rest.map((it) => (
            <Item key={it.id} it={it} src={pictureFor(it)} readAt={read.readAt} />
          ))}
        </ul>
      )}
      {!allOffers && (left > 0 || read.more) && (
        <p className="text-sm text-muted-foreground">
          {left > 0 && !read.more ? t("cards.wallet.left", { count: left }) : t("cards.wallet.more")}
        </p>
      )}
      <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-2">
        <CardLink link={read.link} open={open} panel={panel}>
          {allOffers && left > 0 ? t("cards.wallet.allOffers", { count: read.total }) : t("cards.open")}
        </CardLink>
        <AsOf at={read.readAt} />
      </div>
    </section>
  )
}
