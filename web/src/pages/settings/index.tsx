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
import { Address, AppNames, CloudflareTunnel, Guide, OwnDomain, Programs } from "../address"
import { AddServer, Checks, Lost, MoveMain, OneServer, RemoveServer, Servers, TakeOver } from "../machines"
import { machinesOn } from "../machines/model"
import { AppPeople, Invite, OnePerson, People } from "../people"
import { peopleOn } from "../people/model"
import { Services } from "../services"
import { Accessibility } from "./accessibility"
import { Account } from "./account"
import { Activity } from "./activity"
import { Advanced } from "./advanced"
import { Agents } from "./agents"
import { Appearance } from "./appearance"
import type { BodyProps } from "./body"
import { Components } from "./components"
import { Disks } from "./disks"
import { NewDrive } from "./disks-new"
import { OneDisk } from "./disks-one"
import { General } from "./general"
import { GitAccess } from "./git"
import { HeadContext, type Head } from "./head"
import { Holes, OneHole } from "./holes"
import { Integrations } from "./integrations"
import { KeyboardPage } from "./keyboard"
import { Keys } from "./keys"
import { Languages } from "./languages"
import { OneLanguage } from "./languages-one"
import { Log } from "./log"
import {
  isThere,
  parentOf,
  partsOn,
  placeOf,
  SETTINGS_GROUPS,
  SETTINGS_PAGE_IDS,
  settingsPageOf,
  settingsPath,
  topOf,
} from "./map"
import type { SettingsPageId, SettingsPart } from "./map"
import { Models } from "./models"
import { Notifications } from "./notifications"
import { PopcanLink } from "./popcan"
import { Repair } from "./repair"
import { Rules } from "./rules"
import { findSettings } from "./search"
import { Sent } from "./sent"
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
  people: People,
  "people/invite": Invite,
  "people/one": OnePerson,
  "people/app": AppPeople,
  agents: Agents,
  "agents/services": Services,
  "agents/models": Models,
  "agents/rules": Rules,
  address: Address,
  "address/own": OwnDomain,
  "address/cloudflare": CloudflareTunnel,
  "address/guide": Guide,
  "address/apps": AppNames,
  "address/claude": Programs,
  system: System,
  "system/night": Upkeep,
  "system/storage": Storage,
  "system/disks": Disks,
  "system/disk": OneDisk,
  "system/drive": NewDrive,
  "system/log": Log,
  "system/holes": Holes,
  "system/hole": OneHole,
  components: Components,
  "components/languages": Languages,
  "components/language": OneLanguage,
  servers: Servers,
  "servers/add": AddServer,
  "servers/move": MoveMain,
  "servers/take": TakeOver,
  "servers/one": OneServer,
  "servers/checks": Checks,
  "servers/remove": RemoveServer,
  "servers/lost": Lost,
  advanced: Advanced,
  "advanced/popcan": PopcanLink,
  "advanced/sent": Sent,
  "advanced/webhooks": Integrations,
  "advanced/git": GitAccess,
  "advanced/activity": Activity,
}

const LIST = "/settings"

/** Until the settings are read nobody knows whether the page is there. */
const pageThere = (id: SettingsPageId | undefined, ready: boolean, on: readonly SettingsPart[]) =>
  id !== undefined && ready && !isThere(id, on) ? undefined : id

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
  const on = partsOn(machinesOn(s), peopleOn(s))
  const asked = pageThere(settingsPageOf(tab, part), s.ready, on)
  const page = asked ?? pageThere(settingsPageOf(tab), s.ready, on) ?? "general"
  const list = narrow && !asked
  const above = parentOf(page)
  const title = head?.title ?? t(placeOf(page).label)
  const parent =
    head?.parent ?? (above && { label: t(placeOf(above).label), onBack: () => navigate(settingsPath(above)) })
  const named = head?.titleLang ? (
    <span lang={head.titleLang} dir="auto">
      {title}
    </span>
  ) : (
    title
  )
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
  }, [at, before, narrow, root])

  useEffect(() => {
    if (!wanted || wanted.page !== page || !root.current) return undefined
    return showRow(
      root.current.querySelector<HTMLElement>('[data-slot="settings-map-page"]') ?? root.current,
      wanted.label,
    )
  }, [wanted, page, root])

  const Body = BODIES[page]
  const found = query.trim() ? findSettings(query, on) : []
  return (
    <PageShell
      section="settings"
      pageKey={narrow ? `settings:${list ? "" : at}` : "settings"}
      title={narrow && !list ? named : undefined}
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
            items: SETTINGS_PAGE_IDS.filter((id) => placeOf(id).group === group && isThere(id, on)).map((id) => ({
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
          title={named}
          description={head?.description}
          aside={head?.aside}
          parent={parent}
        >
          {s.error && !s.ready ? <LoadError {...kitProps.loadError} onRetry={s.reload} /> : null}
          {isThere(page, on) ? <Body key={page} s={s} now={now} item={item} /> : null}
        </SettingsMap>
      </HeadContext>
    </PageShell>
  )
}
