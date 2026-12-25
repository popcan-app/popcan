import { LoadError, SettingsMap } from "@popcan/ui"
import { useEffect, useRef, useState, type ComponentType } from "react"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { navigate } from "../../lib/router"
import { useSettings } from "../../lib/settings"
import { useNarrow } from "../../lib/use-narrow"
import { useNow } from "../../lib/use-now"
import type { RouteProps } from "../../routes"
import { PageShell } from "../../shell/page-shell"
import { Address, CloudflareTunnel, Guide, OwnDomain, Programs } from "../address"
import { AddServer, Checks, Lost, OneServer, RemoveServer, Servers } from "../machines"
import { machinesOn } from "../machines/model"
import { Services } from "../services"
import { Accessibility } from "./accessibility"
import { Account } from "./account"
import { Activity } from "./activity"
import { Advanced } from "./advanced"
import { Agents } from "./agents"
import { Appearance } from "./appearance"
import type { BodyProps } from "./body"
import { General } from "./general"
import { GitAccess } from "./git"
import { HeadContext, type Head } from "./head"
import { Integrations } from "./integrations"
import { KeyboardPage } from "./keyboard"
import { Keys } from "./keys"
import { Log } from "./log"
import { parentOf, placeOf, SETTINGS_GROUPS, SETTINGS_PAGE_IDS, settingsPageOf, settingsPath, topOf } from "./map"
import type { SettingsPageId } from "./map"
import { Models } from "./models"
import { Notifications } from "./notifications"
import { PopcanLink } from "./popcan"
import { Repair } from "./repair"
import { Rules } from "./rules"
import { findSettings } from "./search"
import { showRow } from "./show-row"
import { Statement } from "./statement"
import { Storage } from "./storage"
import { System } from "./system"
import { Upkeep } from "./upkeep"
import { useMapNotes } from "./notes"
import { Voice } from "./voice"

const BODIES: Readonly<Record<SettingsPageId, ComponentType<BodyProps>>> = {
  general: General,
  appearance: Appearance,
  notifications: Notifications,
  accessibility: Accessibility,
  "accessibility/keyboard": KeyboardPage,
  "accessibility/voice": Voice,
  "accessibility/fixes": Repair,
  "accessibility/statement": Statement,
  account: Account,
  "account/keys": Keys,
  agents: Agents,
  "agents/services": Services,
  "agents/models": Models,
  "agents/rules": Rules,
  address: Address,
  "address/own": OwnDomain,
  "address/cloudflare": CloudflareTunnel,
  "address/guide": Guide,
  "address/claude": Programs,
  system: System,
  "system/night": Upkeep,
  "system/storage": Storage,
  "system/log": Log,
  servers: Servers,
  "servers/add": AddServer,
  "servers/one": OneServer,
  "servers/checks": Checks,
  "servers/remove": RemoveServer,
  "servers/lost": Lost,
  advanced: Advanced,
  "advanced/popcan": PopcanLink,
  "advanced/webhooks": Integrations,
  "advanced/git": GitAccess,
  "advanced/activity": Activity,
}

const LIST = "/settings"

export default function Page({ match }: RouteProps) {
  const now = useNow(60_000)
  const s = useSettings()
  const narrow = useNarrow()
  const notes = useMapNotes(s)
  const [query, setQuery] = useState("")
  const [head, setHead] = useState<Head>()
  const [wanted, setWanted] = useState<{ page: SettingsPageId; label: string }>()
  const root = useRef<HTMLDivElement>(null)

  const { tab, part, item } = match.params
  const several = machinesOn(s)
  const known = (id: SettingsPageId | undefined) =>
    id !== undefined && placeOf(id).machines && s.ready && !several ? undefined : id
  const asked = known(settingsPageOf(tab, part))
  const page = asked ?? known(settingsPageOf(tab)) ?? "general"
  const list = narrow && !asked
  const above = parentOf(page)
  const title = head?.title ?? t(placeOf(page).label)
  const parent =
    head?.parent ?? (above && { label: t(placeOf(above).label), onBack: () => navigate(settingsPath(above)) })
  const at = item === undefined ? page : `${page}/${item}`

  const before = useRef(at)
  useEffect(() => {
    const last = before.current
    before.current = at
    if (narrow || last === at || !at.includes("/")) return
    const heading = root.current?.querySelector<HTMLElement>('[data-slot="settings-map-page"] h2')
    if (!heading) return
    heading.tabIndex = -1
    heading.focus()
  }, [at, narrow])

  useEffect(() => {
    if (!wanted || wanted.page !== page || !root.current) return undefined
    return showRow(
      root.current.querySelector<HTMLElement>('[data-slot="settings-map-page"]') ?? root.current,
      wanted.label,
    )
  }, [wanted, page])

  const Body = BODIES[page]
  const found = query.trim() ? findSettings(query, several) : []
  return (
    <PageShell
      section="settings"
      pageKey={narrow ? `settings:${list ? "" : at}` : "settings"}
      title={narrow && !list ? title : undefined}
      onBack={narrow && !list ? (parent?.onBack ?? (() => navigate(LIST))) : undefined}
      backLabel={narrow && !list ? (parent?.label ?? t("shell.section.settings")) : undefined}
    >
      <HeadContext value={setHead}>
        <SettingsMap
          ref={root}
          {...kitProps.settingsMap}
          groups={SETTINGS_GROUPS.map((group) => ({
            id: group,
            label: t(`settings.map.group.${group}`),
            items: SETTINGS_PAGE_IDS.filter(
              (id) => placeOf(id).group === group && (several || !placeOf(id).machines),
            ).map((id) => ({
              id,
              label: t(placeOf(id).label),
              description: t(placeOf(id).about),
              value: notes[id]?.value,
              mark: notes[id]?.mark,
            })),
          }))}
          value={topOf(page)}
          onValueChange={(id) => {
            const next = settingsPageOf(id)
            if (next) navigate(settingsPath(next))
          }}
          query={query}
          onQueryChange={setQuery}
          results={found.map((f) => ({ id: f.id, label: f.label, description: f.place }))}
          onResult={(id) => {
            const hit = found.find((f) => f.id === id)
            if (!hit) return
            setWanted(hit.row ? { page: hit.page, label: hit.label } : undefined)
            navigate(settingsPath(hit.page))
          }}
          list={list}
          title={title}
          description={head?.description}
          aside={head?.aside}
          parent={parent}
        >
          {s.error && !s.ready ? <LoadError {...kitProps.loadError} onRetry={s.reload} /> : null}
          {placeOf(page).machines && !several ? null : <Body key={page} s={s} now={now} item={item} />}
        </SettingsMap>
      </HeadContext>
    </PageShell>
  )
}
