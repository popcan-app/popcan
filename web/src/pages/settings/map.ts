import type { MessageKey } from "../../i18n"

export const SETTINGS_GROUPS = ["panel", "access", "server"] as const
export type SettingsGroupId = (typeof SETTINGS_GROUPS)[number]

/** Parts of Popcan that are off until the owner turns them on. */
export type SettingsPart = "machines" | "apps"

interface Place {
  /** Where the page stands in the map. A page inside a page has none. */
  group?: SettingsGroupId
  label: MessageKey
  about: MessageKey
  /** The part of Popcan that has to be on for the page to be there. */
  needs?: SettingsPart
  /** It is about one thing its address names, so a search does not offer it. */
  item?: true
}

/** Every page of Settings by its address after /settings/. A page inside a page has the address of that page before its own. */
export const SETTINGS_PAGES = {
  general: { group: "panel", label: "settings.map.general.label", about: "settings.map.general.about" },
  appearance: { group: "panel", label: "settings.map.appearance.label", about: "settings.map.appearance.about" },
  notifications: {
    group: "panel",
    label: "settings.map.notifications.label",
    about: "settings.map.notifications.about",
  },
  accessibility: {
    group: "panel",
    label: "settings.map.accessibility.label",
    about: "settings.map.accessibility.about",
  },
  "accessibility/keyboard": { label: "settings.map.keyboard.label", about: "settings.map.keyboard.about" },
  "accessibility/voice": { label: "settings.map.voice.label", about: "settings.map.voice.about" },
  "accessibility/fixes": { label: "settings.map.fixes.label", about: "settings.map.fixes.about" },
  "accessibility/statement": { label: "settings.map.statement.label", about: "settings.map.statement.about" },
  account: { group: "access", label: "settings.map.account.label", about: "settings.map.account.about" },
  "account/keys": { label: "settings.map.keys.label", about: "settings.map.keys.about" },
  people: { group: "access", label: "settings.map.people.label", about: "settings.map.people.about", needs: "apps" },
  "people/invite": {
    label: "settings.map.personInvite.label",
    about: "settings.map.personInvite.about",
    needs: "apps",
  },
  "people/one": {
    label: "settings.map.personOne.label",
    about: "settings.map.personOne.about",
    needs: "apps",
    item: true,
  },
  "people/app": {
    label: "settings.map.personApp.label",
    about: "settings.map.personApp.about",
    needs: "apps",
    item: true,
  },
  agents: { group: "access", label: "settings.map.agents.label", about: "settings.map.agents.about" },
  "agents/services": { label: "settings.map.services.label", about: "settings.map.services.about" },
  "agents/models": { label: "settings.map.models.label", about: "settings.map.models.about" },
  "agents/rules": { label: "settings.map.rules.label", about: "settings.map.rules.about" },
  address: { group: "access", label: "settings.map.address.label", about: "settings.map.address.about" },
  "address/own": { label: "settings.map.addressOwn.label", about: "settings.map.addressOwn.about" },
  "address/cloudflare": { label: "settings.map.cloudflare.label", about: "settings.map.cloudflare.about" },
  "address/guide": { label: "settings.map.addressGuide.label", about: "settings.map.addressGuide.about" },
  "address/apps": {
    label: "settings.map.addressApps.label",
    about: "settings.map.addressApps.about",
    needs: "apps",
  },
  "address/claude": { label: "settings.map.claude.label", about: "settings.map.claude.about" },
  system: { group: "server", label: "settings.map.system.label", about: "settings.map.system.about" },
  "system/night": { label: "settings.map.night.label", about: "settings.map.night.about" },
  "system/storage": { label: "settings.map.storage.label", about: "settings.map.storage.about" },
  "system/disks": { label: "settings.map.disks.label", about: "settings.map.disks.about" },
  "system/disk": { label: "settings.map.disk.label", about: "settings.map.disk.about", item: true },
  "system/drive": { label: "settings.map.drive.label", about: "settings.map.drive.about", item: true },
  "system/log": { label: "settings.map.log.label", about: "settings.map.log.about" },
  "system/holes": { label: "settings.map.holes.label", about: "settings.map.holes.about" },
  "system/hole": { label: "settings.map.hole.label", about: "settings.map.hole.about", item: true },
  components: { group: "server", label: "settings.map.components.label", about: "settings.map.components.about" },
  "components/languages": { label: "settings.map.languages.label", about: "settings.map.languages.about" },
  "components/language": {
    label: "settings.map.languageOne.label",
    about: "settings.map.languageOne.about",
    item: true,
  },
  servers: {
    group: "server",
    label: "settings.map.servers.label",
    about: "settings.map.servers.about",
    needs: "machines",
  },
  "servers/add": { label: "settings.map.serverAdd.label", about: "settings.map.serverAdd.about", needs: "machines" },
  "servers/move": { label: "settings.map.serverMove.label", about: "settings.map.serverMove.about", needs: "machines" },
  "servers/take": { label: "settings.map.serverTake.label", about: "settings.map.serverTake.about", needs: "machines" },
  "servers/one": {
    label: "settings.map.serverOne.label",
    about: "settings.map.serverOne.about",
    needs: "machines",
    item: true,
  },
  "servers/checks": {
    label: "settings.map.serverChecks.label",
    about: "settings.map.serverChecks.about",
    needs: "machines",
    item: true,
  },
  "servers/remove": {
    label: "settings.map.serverRemove.label",
    about: "settings.map.serverRemove.about",
    needs: "machines",
    item: true,
  },
  "servers/lost": {
    label: "settings.map.serverLost.label",
    about: "settings.map.serverLost.about",
    needs: "machines",
    item: true,
  },
  advanced: { group: "server", label: "settings.map.advanced.label", about: "settings.map.advanced.about" },
  "advanced/popcan": { label: "settings.map.popcan.label", about: "settings.map.popcan.about" },
  "advanced/sent": { label: "settings.map.sent.label", about: "settings.map.sent.about" },
  "advanced/webhooks": { label: "settings.map.webhooks.label", about: "settings.map.webhooks.about" },
  "advanced/git": { label: "settings.map.git.label", about: "settings.map.git.about" },
  "advanced/activity": { label: "settings.map.activity.label", about: "settings.map.activity.about" },
} as const satisfies Record<string, Place>

export type SettingsPageId = keyof typeof SETTINGS_PAGES

export const SETTINGS_PAGE_IDS = Object.keys(SETTINGS_PAGES) as SettingsPageId[]

export const placeOf = (id: SettingsPageId): Place => SETTINGS_PAGES[id]

export const partsOn = (machines: boolean, apps: boolean): readonly SettingsPart[] => [
  ...(machines ? (["machines"] as const) : []),
  ...(apps ? (["apps"] as const) : []),
]

export function isThere(id: SettingsPageId, on: readonly SettingsPart[]): boolean {
  const { needs } = placeOf(id)
  return needs === undefined || on.includes(needs)
}

export const settingsPath = (id: SettingsPageId): string => `/settings/${id}`

/** The page an address names, or undefined. */
export function settingsPageOf(tab: string | undefined, part?: string): SettingsPageId | undefined {
  const id = part === undefined ? tab : `${tab}/${part}`
  return SETTINGS_PAGE_IDS.find((x) => x === id)
}

/** The page above one that stands inside another. */
export function parentOf(id: SettingsPageId): SettingsPageId | undefined {
  return id.includes("/") ? settingsPageOf(id.split("/")[0]) : undefined
}

export const topOf = (id: SettingsPageId): SettingsPageId => parentOf(id) ?? id

/** The pages a search can offer: none about one thing its address names, and no page of a part that is off. */
export const pagesToFind = (on: readonly SettingsPart[]): SettingsPageId[] =>
  SETTINGS_PAGE_IDS.filter((id) => !placeOf(id).item && isThere(id, on))
