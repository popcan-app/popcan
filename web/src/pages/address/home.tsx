import { LinkRow, LinkRowList, type Status } from "@popcan/ui"
import { useState, type ReactNode } from "react"
import {
  addressGet,
  settingsPut,
  tokensList,
  tunnelGet,
  type AddressAddressNow,
  type TunnelOverview,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { when } from "../../lib/format"
import { followLink, navigate } from "../../lib/router"
import type { Settings } from "../../lib/settings"
import { useQuery } from "../../lib/use-query"
import { peopleOn } from "../people/model"
import type { BodyProps } from "../settings/body"
import { placeOf as pageOf, settingsPath, type SettingsPageId } from "../settings/map"
import {
  checkedAt,
  foundOf,
  hostOf,
  isHere,
  isSoft,
  placeOf,
  type AddressKind,
  type Found,
  type Place,
} from "./address-model"
import { Act, AddressRow, HereRow, Outside, Row, Rows, Section, StatusLine, Text, Unread } from "./bits"
import { startCheck, useChecking } from "./check"
import { Disconnect } from "./disconnect"
import { Failure } from "./failures"
import { MoveDialog, Moved, type Moving } from "./moving"
import { programsOf } from "./programs"
import { clearAddresses } from "./save"
import { errorOf, tunnelView, type TunnelView } from "./tunnel-model"
import { CloudflareWay, Way, type LinkState } from "./way"

const DASH = "https://dash.cloudflare.com"
const POLL = 5_000

function Links({ children }: { children: ReactNode }) {
  return (
    <div onClick={followLink} className="border-t border-border">
      <LinkRowList variant="plain">{children}</LinkRowList>
    </div>
  )
}

function PageLink({ page, ...rest }: { page: SettingsPageId; label?: string; description?: string; value?: string }) {
  return <LinkRow label={t(pageOf(page).label)} href={settingsPath(page)} {...rest} />
}

function ProgramsLink({ value, off }: { value: string; off?: boolean }) {
  return (
    <PageLink
      page="address/claude"
      description={t(off ? "settings.address.programs.needs" : pageOf("address/claude").about)}
      value={value}
    />
  )
}

function AppsLink({ s }: { s: Settings }) {
  return peopleOn(s) ? <PageLink page="address/apps" description={t(pageOf("address/apps").about)} /> : null
}

interface Parts {
  s: Settings
  now: number
  at: AddressAddressNow
  tunnel: TunnelOverview | undefined
  place: Place
  programs: string
  reload: () => void
  onMoved: (m: Moving) => void
}

function Off({ s, tunnel, place, programs }: Parts) {
  const none = tunnel?.state === "unavailable"
  return (
    <>
      {tunnel?.failed?.doing === "connect" ? (
        <StatusLine
          status="error"
          action={
            <Act className="-me-4" onClick={() => navigate(settingsPath("address/cloudflare"))}>
              {t("settings.address.notMade.why")}
            </Act>
          }
        >
          {t("settings.address.notMade.line")}
        </StatusLine>
      ) : (
        <StatusLine status="off">{t(`settings.address.off.${place.kind}`)}</StatusLine>
      )}
      <Section title={t("settings.address.anywhere.title")}>
        <Links>
          <PageLink page="address/own" description={t(pageOf("address/own").about)} />
          {none ? (
            <LinkRow
              label={t(pageOf("address/cloudflare").label)}
              description={t("settings.address.noTunnel")}
              disabled
            />
          ) : (
            <PageLink page="address/cloudflare" description={t(pageOf("address/cloudflare").about)} />
          )}
        </Links>
      </Section>
      <Section title={t("settings.address.now.title")}>
        <Rows>
          <HereRow place={place} />
        </Rows>
      </Section>
      <Section title={t("settings.address.more.title")}>
        <Links>
          <ProgramsLink off value={programs} />
          <AppsLink s={s} />
        </Links>
      </Section>
    </>
  )
}

function Working({ tunnel, place }: Parts) {
  const making = tunnel?.doing !== "disconnect"
  return (
    <>
      <StatusLine status="busy">
        {t(making ? "settings.address.working.making" : "settings.address.working.removing")}
      </StatusLine>
      <CloudflareWay links={making ? ["busy", "busy"] : ["off", "busy"]} />
      <Text>{t("settings.address.working.text")}</Text>
      <Section title={t("settings.address.list.title")}>
        <Rows>
          {making && tunnel?.earlierPanel ? (
            <AddressRow
              label={t("settings.address.panel.label")}
              address={withScheme(tunnel.earlierPanel)}
              note={t("settings.address.working.until")}
            />
          ) : null}
          <HereRow place={place} />
        </Rows>
      </Section>
    </>
  )
}

const withScheme = (host: string): string => (host.includes("://") ? host : `https://${host}`)

function waysOf(first: Found | undefined, checking: boolean): [LinkState, LinkState] {
  if (checking) return ["busy", "busy"]
  if (!first || isSoft(first)) return ["open", "open"]
  if (first.problem === "unreachable") return ["broken", "off"]
  return first.problem === "noTls" ? ["broken", "open"] : ["open", "broken"]
}

function Earlier({ before, to }: { before: string; to: string }) {
  return (
    <section className="grid gap-1.5 border-y border-border py-4">
      <h3 className="text-title font-medium [overflow-wrap:anywhere]">
        {t("settings.address.earlier.title", { host: hostOf(before) })}
      </h3>
      <Text>
        {isHere(before, window.location.origin) ? `${t("settings.address.earlier.here")}. ` : ""}
        {t("settings.address.earlier.text", { to: hostOf(to) })}
      </Text>
      <Outside href={to}>{t("settings.address.open", { what: hostOf(to) })}</Outside>
    </section>
  )
}

function Own({ s, now, at, place, programs, reload, onMoved }: Parts) {
  const [asking, setAsking] = useState(false)
  const [busy, setBusy] = useState(false)
  const checking = useChecking(reload)
  const addresses = { panel: at.panel.address ?? "", pages: at.pages.address ?? "" }
  const kinds: AddressKind[] = addresses.pages ? ["panel", "pages"] : ["panel"]
  const checked = checkedAt(at)
  const all = checked === undefined ? [] : foundOf(at)
  const [first, ...rest] = all
  const soft = first !== undefined && isSoft(first)
  const proxy = s.get("server.proxy")
  const using = isHere(addresses.panel, window.location.origin)
  const again = () => startCheck(kinds)
  const line = (): [Status, string] => {
    if (checking) return ["busy", t("settings.address.check.running")]
    if (checked === undefined) return ["off", t("settings.address.check.never")]
    const time = when(checked, now)
    if (!first)
      return ["ok", t(addresses.pages ? "settings.address.check.both" : "settings.address.check.one", { time })]
    if (soft) return ["warn", t("settings.address.check.soft")]
    return ["error", t("settings.address.check.bad", { count: all.length, host: hostOf(addresses[first.kind]), time })]
  }
  const noteOf = (kind: AddressKind) => {
    if (checking || checked === undefined) return undefined
    const [bad, ...more] = all.filter((f) => f.kind === kind)
    if (!bad) return t("settings.address.check.works")
    const short = t(`settings.address.fail.${bad.problem}.short`)
    return (
      <span className={isSoft(bad) ? undefined : "text-danger"}>
        {more.length > 0 ? t("settings.address.check.more", { first: short, count: more.length }) : short}
      </span>
    )
  }
  const turnOff = () => {
    setBusy(true)
    void attempt(() => clearAddresses({ ...addresses, proxy })).then((ok) => {
      setBusy(false)
      setAsking(false)
      if (ok && using) {
        onMoved({ to: "" })
        return
      }
      s.reload()
      reload()
    })
  }
  const trust = (ip: string) =>
    void attempt(() => settingsPut({ key: "server.proxy" }, { value: ip })).then((ok) => {
      if (!ok) return
      s.reload()
      again()
    })
  const [status, text] = line()
  const shown = first && !checking ? first : undefined
  return (
    <>
      <StatusLine
        status={status}
        action={
          shown ? undefined : (
            <Act className="-me-4" loading={checking} onClick={again}>
              {t(checked === undefined ? "settings.address.check.run" : "settings.address.check.again")}
            </Act>
          )
        }
      >
        {text}
      </StatusLine>
      {at.before ? <Earlier before={at.before} to={addresses.panel} /> : null}
      {checking || shown ? (
        <Way
          nodes={[
            { label: t("settings.address.way.browser") },
            { label: t("settings.address.way.proxy"), note: proxy || shown?.proxy },
            { label: t("settings.address.way.panel") },
          ]}
          links={waysOf(shown, checking)}
        />
      ) : null}
      {shown ? (
        <Failure
          found={shown}
          rest={rest}
          addresses={addresses}
          place={place}
          busy={checking}
          onAgain={again}
          onTrust={trust}
          onEdit={() => navigate(settingsPath("address/own"))}
          onGuide={() => navigate(settingsPath("address/guide"))}
        />
      ) : null}
      <Section title={t("settings.address.list.title")}>
        <Rows>
          <AddressRow label={t("settings.address.panel.label")} address={addresses.panel} note={noteOf("panel")} />
          {addresses.pages ? (
            <AddressRow label={t("settings.address.pages.label")} address={addresses.pages} note={noteOf("pages")} />
          ) : (
            <Row label={t("settings.address.pages.label")}>
              <span className="text-muted-foreground">{t("settings.address.pages.none")}</span>
            </Row>
          )}
          <HereRow place={place} />
        </Rows>
        {checked !== undefined && !first && !checking ? (
          <Text className="pt-1 text-sm">{t("settings.address.check.from")}</Text>
        ) : null}
      </Section>
      <Section title={t("settings.address.more.title")}>
        <Links>
          <ProgramsLink value={programs} />
          <AppsLink s={s} />
          <PageLink page="address/own" label={t("settings.address.own.change")} value={proxy || undefined} />
          <PageLink page="address/guide" description={t(pageOf("address/guide").about)} />
          <PageLink page="address/cloudflare" />
        </Links>
        <Act variant="danger-ghost" className="mt-2 -ms-4 justify-self-start" onClick={() => setAsking(true)}>
          {t("settings.address.own.off")}
        </Act>
      </Section>
      {asking ? (
        <MoveDialog
          from={addresses.panel}
          to=""
          using={using}
          busy={busy}
          place={place}
          onClose={() => setAsking(false)}
          onMove={turnOff}
        />
      ) : null}
    </>
  )
}

type Tunnelled = Exclude<TunnelView, "off" | "making" | "removing">

const STATES: Record<Tunnelled, { status: Status; links?: readonly [LinkState, LinkState] }> = {
  connected: { status: "ok" },
  connecting: { status: "busy", links: ["open", "busy"] },
  slow: { status: "warn", links: ["open", "busy"] },
  helper: { status: "error", links: ["open", "broken"] },
  unfinished: { status: "warn" },
}

function Cloudflare({ view, s, at, tunnel, place, programs, reload, onMoved }: Parts & { view: Tunnelled }) {
  const [asking, setAsking] = useState(false)
  if (!tunnel) return null
  const { status, links } = STATES[view]
  const unfinished = view === "unfinished"
  const stuck = view === "slow" || view === "helper" || unfinished ? view : undefined
  const disconnect = (
    <Act
      variant={view === "slow" ? "ghost" : "danger-ghost"}
      className={view === "slow" ? undefined : "mt-2 -ms-4 justify-self-start"}
      onClick={() => setAsking(true)}
    >
      {t("settings.address.cf.off.open")}
    </Act>
  )
  return (
    <>
      <StatusLine status={status}>
        {t(
          view === "connected"
            ? "settings.address.cf.on"
            : view === "connecting"
              ? "settings.address.cf.connecting"
              : `settings.address.cf.${view}.line`,
        )}
      </StatusLine>
      {tunnel.failed?.doing === "disconnect" ? (
        <Text className="text-danger">
          {t("settings.address.notGone", { why: t(`settings.address.cf.error.${errorOf(tunnel.failed.code)}`) })}
        </Text>
      ) : null}
      {at.before && at.panel.address ? <Earlier before={at.before} to={at.panel.address} /> : null}
      {links ? <CloudflareWay links={links} /> : null}
      {stuck ? (
        <section className="grid gap-4">
          <div className="grid gap-1.5">
            <h3 className="text-xl font-medium tracking-tight">{t(`settings.address.cf.${stuck}.title`)}</h3>
            <Text>{t(`settings.address.cf.${stuck}.text`)}</Text>
          </div>
          {stuck === "slow" ? (
            <div className="flex flex-wrap gap-2">
              <Outside href={DASH} variant="neutral">
                {t("settings.address.cf.dash")}
              </Outside>
              {disconnect}
            </div>
          ) : null}
          {unfinished ? (
            <Act variant="neutral" className="justify-self-start" onClick={() => setAsking(true)}>
              {t("settings.address.cf.clean.open")}
            </Act>
          ) : null}
        </section>
      ) : null}
      <Section title={t("settings.address.list.title")}>
        <Rows>
          {!unfinished && tunnel.panel ? (
            <AddressRow label={t("settings.address.panel.label")} address={withScheme(tunnel.panel)} />
          ) : null}
          {!unfinished && tunnel.pages ? (
            <AddressRow label={t("settings.address.pages.label")} address={withScheme(tunnel.pages)} />
          ) : null}
          <HereRow place={place} />
        </Rows>
      </Section>
      {unfinished ? null : (
        <Section title={t("settings.address.more.title")}>
          <Links>
            <ProgramsLink value={programs} />
            <AppsLink s={s} />
          </Links>
          <Text className="pt-2 text-sm">{t("settings.address.cf.keep")}</Text>
          {view === "slow" ? null : disconnect}
        </Section>
      )}
      {asking ? (
        <Disconnect
          st={tunnel}
          place={place}
          onClose={() => {
            setAsking(false)
            reload()
          }}
          onGone={(m) => {
            setAsking(false)
            if (m) onMoved(m)
            else {
              s.reload()
              reload()
            }
          }}
        />
      ) : null}
    </>
  )
}

export function Address({ s, now }: BodyProps) {
  const at = useQuery("address", () => addressGet(), POLL)
  const tunnel = useQuery("tunnel", () => tunnelGet(), POLL)
  const tokens = useQuery("settings-tokens", () => tokensList())
  const [moved, setMoved] = useState<{ moving: Moving; place: Place }>()
  if (!s.ready || !at.data || (!tunnel.data && !tunnel.error)) return <Unread of={[at]} />
  const place = placeOf(at.data)
  const names = tokens.data && programsOf(tokens.data, now).map((x) => x.name)
  const parts: Parts = {
    s,
    now,
    at: at.data,
    tunnel: tunnel.data,
    place,
    programs: names ? names.join(", ") || t("settings.address.programs.none") : "",
    reload: () => {
      at.reload()
      tunnel.reload()
    },
    onMoved: (moving) => setMoved({ moving, place }),
  }
  const view = tunnel.data ? tunnelView(tunnel.data, now) : "off"
  return (
    <div className="grid min-w-0 gap-9">
      {view === "making" || view === "removing" ? (
        <Working {...parts} />
      ) : view !== "off" ? (
        <Cloudflare {...parts} view={view} />
      ) : at.data.panel.address ? (
        <Own {...parts} />
      ) : (
        <Off {...parts} />
      )}
      {moved ? <Moved {...moved} onStay={() => setMoved(undefined)} /> : null}
    </div>
  )
}
