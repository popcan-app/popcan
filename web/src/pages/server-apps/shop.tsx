import { appColor, appInk, Button, ChipGroup, cn } from "@popcan/ui"
import { useState, type ReactNode } from "react"
import {
  agentStatus,
  type PackRow,
  type ServerApp,
  type ServerAppOffer,
  type ServerShelf,
  type ServerShelfMore,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { Loaded } from "../../lib/loaded"
import { followLink, navigate } from "../../lib/router"
import { useNarrow } from "../../lib/use-narrow"
import { useQuery, type Query } from "../../lib/use-query"
import { agentPath } from "../addresses"
import { usePacks } from "../packs/list"
import { packsBeside, PacksOnShelf } from "../packs/shelf"
import { Act, OpenRow } from "../settings/quiet"
import { Icon, Out, Section, StateLine, Unchecked } from "./bits"
import { byState } from "./model"
import { FILE_PATH, offerPath, serverAppPath, SERVER_PATH, shopPath } from "./paths"
import { findApps, KINDS, kindOf, lackOf, lackText, type Found, type Kind } from "./shop-model"
import { Take } from "./take"
import { Top } from "./top"

const WIDE = 12
const NARROW = 6
const CARDS = 4
const BAD = 3

const NO_MORE: Pick<ServerShelfMore, "apps" | "categories"> = { apps: [], categories: [] }

interface Seen {
  mine: ReadonlyMap<string, ServerApp>
  agent: boolean
  onChanged: () => void
}

const pageOf = (offer: Found) =>
  offer.installed || offer.kept ? serverAppPath(offer.app) : offerPath(offer.app, offer.checked)

const paintOf = (title: string) => `var(--color-app-${appColor(title)})`

/** A calm colour with the icon of an app, only to look at. */
const Face = ({ offer }: { offer: ServerAppOffer }) => (
  <div
    aria-hidden
    className="squircle grid aspect-[16/10] min-w-0 place-items-center overflow-hidden rounded-3xl"
    style={{ background: `color-mix(in oklab, ${paintOf(offer.title)} 30%, var(--color-surface-2))` }}
  >
    <Icon app={offer} size="2xl" />
  </div>
)

const Name = ({ offer, className }: { offer: Found; className: string }) => (
  <h3 className="min-w-0">
    <a
      href={pageOf(offer)}
      onClick={followLink}
      dir="auto"
      className={cn(
        "block max-w-full truncate font-medium outline-hidden after:absolute focus-visible:after:outline-2 focus-visible:after:outline-ring",
        className,
      )}
    >
      {offer.title}
    </a>
  </h3>
)

function Card({ offer, mine, agent, onChanged }: { offer: ServerAppOffer } & Seen) {
  const app = mine.get(offer.app)
  return (
    <li className="group relative grid min-w-0 content-start gap-3.5">
      <Face offer={offer} />
      <div className="flex min-w-0 items-center gap-3">
        <Icon app={offer} className="size-11" />
        <div className="grid min-w-0 flex-1 gap-0.5">
          <Name
            offer={offer}
            className="text-md after:inset-0 after:rounded-3xl focus-visible:after:outline-offset-4"
          />
          {(app || offer.kept) && (
            <span className="text-xs text-muted-foreground">
              {offer.kept || !app ? t("serverapps.offer.kept") : <StateLine app={app} />}
            </span>
          )}
        </div>
        <span className="relative">
          <Take offer={offer} app={app} agent={agent} onChanged={onChanged} />
        </span>
      </div>
      <p dir="auto" className="-mt-1 line-clamp-2 min-h-[2lh] text-base text-pretty text-muted-foreground">
        {offer.text}
      </p>
      {offer.parts > 0 && (
        <p className="-mt-2 text-sm text-muted-foreground">{t("serverapps.shop.parts", { count: offer.parts })}</p>
      )}
    </li>
  )
}

function Small({ offer, text, end }: { offer: Found; text?: string; end?: ReactNode }) {
  return (
    <li className="relative flex min-h-15 min-w-0 items-center gap-3 rounded-xl py-1.5 before:absolute before:-inset-x-2.5 before:inset-y-0 before:rounded-xl hover:before:bg-hover">
      <Icon app={offer} className="relative size-11" />
      <div className="relative grid min-w-0 flex-1 gap-0.5">
        <Name offer={offer} className="text-base after:-inset-2 focus-visible:after:rounded-xl" />
        <span dir="auto" className="line-clamp-2 text-sm text-pretty text-muted-foreground">
          {text ?? offer.text}
        </span>
      </div>
      {end && <span className="relative shrink-0">{end}</span>}
    </li>
  )
}

const Cards = ({ label, children }: { label: string; children: ReactNode }) => (
  <ul
    aria-label={label}
    className="grid min-w-0 grid-cols-3 gap-x-7 gap-y-10 max-lg:grid-cols-2 max-md:grid-cols-1 max-md:gap-y-9"
  >
    {children}
  </ul>
)

const Smalls = ({ label, children }: { label: string; children: ReactNode }) => (
  <ul aria-label={label} className="grid min-w-0 grid-cols-3 gap-x-7 gap-y-2.5 max-lg:grid-cols-2 max-md:grid-cols-1">
    {children}
  </ul>
)

/** The app Popcan shows first, large and in a colour of its own. */
function Featured({ offer, mine, agent, onChanged }: { offer: ServerAppOffer } & Seen) {
  const [broken, setBroken] = useState(false)
  const [picture] = offer.pictures
  const ink = appInk(appColor(offer.title)) === "dark" ? "var(--color-app-ink-dark)" : "var(--color-app-ink)"
  return (
    <section
      aria-label={`${t("serverapps.shop.pick")}: ${offer.title}`}
      className="squircle relative grid min-h-84 min-w-0 grid-cols-[minmax(0,5fr)_minmax(0,7fr)] overflow-hidden rounded-[2rem] max-md:min-h-0 max-md:grid-cols-1 max-md:rounded-3xl"
      style={{ background: paintOf(offer.title), color: ink }}
    >
      <div className="grid content-center justify-items-start gap-4 py-10 ps-10 pe-6 max-md:order-2 max-md:gap-3 max-md:p-5">
        <div className="flex items-center gap-3">
          <Icon app={offer} className="size-11" />
          <span className="text-title font-medium">{t("serverapps.shop.pick")}</span>
        </div>
        <h2 dir="auto" className="text-4xl leading-[1.08] font-medium tracking-tight text-balance max-md:text-2xl">
          {offer.title}
        </h2>
        <p dir="auto" className="max-w-[36ch] text-md text-pretty max-md:text-base">
          {offer.text}
        </p>
        <div className="mt-1 flex flex-wrap items-center gap-2 [&_[data-slot=progress]]:bg-current/25 [&_span]:text-inherit">
          <Take
            offer={offer}
            app={mine.get(offer.app)}
            agent={agent}
            onChanged={onChanged}
            size="lg"
            className="bg-paper px-6 text-paper-foreground not-disabled:not-aria-disabled:hover:bg-paper not-disabled:not-aria-disabled:hover:text-paper-foreground"
          />
          <Button
            asChild
            size="lg"
            variant="ghost"
            className="px-4 text-inherit hover:bg-current/12 hover:text-inherit max-md:min-h-11"
          >
            <a href={pageOf(offer)} onClick={followLink}>
              {t("serverapps.asks.look")}
            </a>
          </Button>
        </div>
      </div>
      <div className="relative grid min-w-0 place-items-center max-md:aspect-[16/9]">
        {picture && !broken ? (
          <img
            src={picture.path}
            alt=""
            draggable={false}
            onError={() => setBroken(true)}
            className="absolute start-0 top-10 h-[calc(100%-2.5rem)] w-[calc(100%+1rem)] max-w-none rounded-ss-2xl object-cover object-top max-md:start-5 max-md:top-5 max-md:h-[calc(100%-1.25rem)] max-md:w-[calc(100%-1.25rem)]"
          />
        ) : (
          <Icon app={offer} size="2xl" className="size-32 max-md:size-24" />
        )}
      </div>
    </section>
  )
}

function Nothing({ query, kind }: { query: string; kind: Kind }) {
  const wanted = query.trim() || t(`serverapps.shop.kind.${kind}`)
  return (
    <div className="grid justify-items-start gap-5 pt-6">
      <div role="status" className="grid gap-2">
        <h2 className="text-3xl font-medium tracking-tight text-balance [overflow-wrap:anywhere] max-md:text-2xl">
          {t("serverapps.shop.none", { query: wanted })}
        </h2>
        <p className="max-w-[56ch] text-md text-pretty text-muted-foreground">{t("serverapps.shop.noneText")}</p>
      </div>
      <div className="flex flex-wrap gap-2 max-md:w-full max-md:[&>*]:w-full">
        <Act
          size="lg"
          variant="neutral"
          onClick={() => navigate(agentPath(t("serverapps.shop.askPrompt", { query: wanted })))}
        >
          {t("serverapps.shop.ask")}
        </Act>
        <Act size="lg" onClick={() => navigate(SERVER_PATH, true)}>
          {t("serverapps.shop.all")}
        </Act>
      </div>
    </div>
  )
}

function Results({
  shelf,
  more,
  query,
  kind,
  several,
  packs,
  ...seen
}: {
  shelf: ServerShelf
  more: Query<ServerShelfMore>
  query: string
  kind: Kind
  several: boolean
  packs: readonly PackRow[]
} & Seen) {
  const narrow = useNarrow()
  const [all, setAll] = useState(false)
  const { apps: listed, categories } = more.data ?? NO_MORE
  const searching = query.trim() !== ""
  const front = !searching && kind === "all"
  const isBad = (o: Found) => !o.installed && !o.kept && lackOf(o, several) !== undefined
  const checked = findApps(
    shelf.apps.filter((o) => o.checked),
    query,
    kind,
    categories,
  )
  const beside = kind === "all" ? packsBeside(packs, query) : []
  const others = findApps(listed, query, kind, categories)
  const good = checked.filter((o) => !isBad(o))
  const rest = others.filter((o) => !isBad(o))
  const bad: Found[] = [...checked, ...others].filter(isBad)
  const count = checked.length + others.length + beside.length
  if (count === 0 && (more.data || more.error)) return <Nothing query={query} kind={kind} />
  const few = front && narrow
  const cut = front && !all
  const shown = cut ? rest.slice(0, narrow ? NARROW : WIDE) : rest
  const featured = front ? good.find((o) => o.app === shelf.featured) : undefined
  const cards = few ? good.slice(0, CARDS) : good
  return (
    <>
      {featured && <Featured offer={featured} {...seen} />}
      {searching && more.data && (
        <p role="status" className="-mb-4 text-base text-muted-foreground">
          {t("serverapps.shop.found", { count, query: query.trim() })}
        </p>
      )}
      {good.length > 0 && (
        <Section title={t("serverapps.offer.checked")} text={front ? t("serverapps.shop.checkedText") : undefined}>
          <Cards label={t("serverapps.offer.checked")}>
            {cards.map((o) => (
              <Card key={o.app} offer={o} {...seen} />
            ))}
          </Cards>
          {good.length > cards.length && (
            <Smalls label={t("serverapps.shop.checkedMore")}>
              {good.slice(cards.length).map((o) => (
                <Small
                  key={o.app}
                  offer={o}
                  end={<Take offer={o} app={seen.mine.get(o.app)} agent={seen.agent} onChanged={seen.onChanged} />}
                />
              ))}
            </Smalls>
          )}
        </Section>
      )}
      {(front || beside.length > 0) && <PacksOnShelf rows={beside} query={query} />}
      <Loaded q={more}>
        {({ source }) =>
          rest.length > 0 && (
            <Section
              title={t("serverapps.shop.more")}
              note={<Unchecked />}
              text={
                <>
                  {t("serverapps.shop.moreText")}{" "}
                  <Out href={source.page}>
                    {t("serverapps.shop.source", { name: source.name, licence: source.licence })}
                  </Out>
                </>
              }
            >
              <Smalls label={`${t("serverapps.shop.more")}, ${t("serverapps.shop.unchecked")}`}>
                {shown.map((o) => (
                  <Small key={o.app} offer={o} />
                ))}
              </Smalls>
              {shown.length < rest.length && (
                <Act size="lg" className="justify-self-start max-md:w-full" onClick={() => setAll(true)}>
                  {t("serverapps.shop.showAll", { count: rest.length })}
                </Act>
              )}
            </Section>
          )
        }
      </Loaded>
      {bad.length > 0 && (
        <Section title={t("serverapps.shop.unfit")} text={t("serverapps.shop.unfitText")}>
          <Smalls label={t("serverapps.shop.unfit")}>
            {(cut ? bad.slice(0, BAD) : bad).map((o) => (
              <Small
                key={`${o.checked}:${o.app}`}
                offer={o}
                text={lackText(o, lackOf(o, several) ?? "broken", shelf.room)}
              />
            ))}
          </Smalls>
          {cut && bad.length > BAD && (
            <Act size="lg" className="justify-self-start max-md:w-full" onClick={() => setAll(true)}>
              {t("serverapps.shop.showAll", { count: bad.length })}
            </Act>
          )}
        </Section>
      )}
      {front && (
        <div className="border-y border-border">
          <OpenRow label={t("serverapps.own.title")} hint={t("serverapps.own.hint")} href={FILE_PATH} />
        </div>
      )}
    </>
  )
}

/** The apps for this server: those Popcan checked, those of a public list, and those that do not fit. */
export function Shop({
  apps,
  shelf,
  more,
  query,
  of,
  several,
  onChanged,
}: {
  apps: readonly ServerApp[]
  shelf: Query<ServerShelf>
  more: Query<ServerShelfMore>
  query: string
  of: string | null
  several: boolean
  onChanged: () => void
}) {
  const kind = kindOf(of)
  const status = useQuery("agent-status", () => agentStatus())
  // Until it is known, the page of the app comes first, which has both ways.
  const agent = status.data ? status.data.connections > 0 : status.loading
  const packs = usePacks().data ?? []
  const mine = new Map(apps.filter((a) => a.state !== "removed").map((a) => [a.id, a]))
  return (
    <>
      <div className="grid min-w-0 gap-3">
        <Top
          view="shop"
          count={byState(apps).here.length}
          query={query}
          onQuery={(q) => navigate(shopPath(q, kind), true)}
        />
        <ChipGroup
          label={t("serverapps.shop.kinds")}
          items={KINDS.map((k) => ({ value: k, label: t(`serverapps.shop.kind.${k}`) }))}
          value={kind}
          onValueChange={(next) => navigate(shopPath(query, kindOf(next)), true)}
          className="flex-nowrap overflow-x-auto [scrollbar-width:none] max-md:-mx-4 max-md:max-w-none max-md:px-4 [&_[data-slot=chip]]:min-h-9 [&_[data-slot=chip]]:px-3.5 [&_[data-slot=chip]]:text-base max-md:[&_[data-slot=chip]]:min-h-11"
        />
      </div>
      <Loaded q={shelf}>
        {(s) => (
          <Results
            key={query.trim() || kind !== "all" ? "found" : "front"}
            shelf={s}
            more={more}
            query={query}
            kind={kind}
            several={several}
            packs={packs}
            mine={mine}
            agent={agent}
            onChanged={onChanged}
          />
        )}
      </Loaded>
    </>
  )
}
