import { AppIcon } from "@popcan/ui"
import { serverShelfList, type ServerAppOffer } from "../../api/api.gen"
import { locale, t } from "../../i18n"
import { Loaded } from "../../lib/loaded"
import { followLink } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { OpenRow } from "../settings/quiet"
import { Lead } from "./bits"
import { fitsText, smallOf } from "./model"
import { FILE_PATH, offerPath, serverAppPath } from "./paths"

function standing(o: ServerAppOffer, small: boolean): string {
  if (o.kept) return t("serverapps.offer.kept")
  if (o.installed) return t("serverapps.offer.installed")
  if (o.broken) return t("serverapps.offer.broken")
  const [lacks] = o.missing
  if (lacks) return t(`serverapps.offer.missing.${lacks}`)
  return t(small ? "serverapps.offer.small" : "serverapps.offer.fits")
}

function Offer({ offer, small }: { offer: ServerAppOffer; small: boolean }) {
  const here = offer.installed || offer.kept
  const well = here || (!offer.broken && offer.missing.length === 0)
  return (
    <li>
      <a
        href={here ? serverAppPath(offer.app) : offerPath(offer.app)}
        onClick={followLink}
        className="flex min-h-16 min-w-0 items-center gap-3 py-3 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
      >
        <AppIcon name={offer.title} size="lg" />
        <span className="grid min-w-0 flex-1 gap-px">
          <span className="font-medium">{t(`serverapps.purpose.${offer.purpose}`)}</span>
          <span className="text-sm text-muted-foreground [overflow-wrap:anywhere]">
            <span className="text-foreground">{offer.title}</span>. {offer.text}
          </span>
        </span>
        <span
          className={
            well
              ? "max-w-[30%] shrink-0 text-end text-sm text-muted-foreground"
              : "max-w-[30%] shrink-0 text-end text-sm text-warn"
          }
        >
          {standing(offer, small)}
        </span>
      </a>
    </li>
  )
}

/** The apps Popcan checked, by what they are for, and the way to any other. */
export function Shelf() {
  const q = useQuery("server-shelf", () => serverShelfList())
  return (
    <>
      <Lead title={t("serverapps.shelf.title")}>
        <p>{t("serverapps.shelf.about")}</p>
        {q.data?.fits && <p className="text-foreground">{fitsText(q.data.fits, locale)}</p>}
      </Lead>
      <Loaded q={q}>
        {({ apps: offers, fits }) => {
          const small = smallOf(offers, fits)
          return (
            offers.length > 0 && (
              <ul
                aria-label={t("serverapps.shelf.list")}
                className="grid min-w-0 divide-y divide-border border-y border-border"
              >
                {offers.map((o) => (
                  <Offer key={o.app} offer={o} small={small.has(o.app)} />
                ))}
              </ul>
            )
          )
        }}
      </Loaded>
      <OpenRow label={t("serverapps.own.title")} hint={t("serverapps.own.hint")} href={FILE_PATH} />
    </>
  )
}
