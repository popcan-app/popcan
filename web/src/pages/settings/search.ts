import { type MessageKey, t } from "../../i18n"
import { ADDRESS_ROWS } from "../address/search"
import { SERVICE_ROWS } from "../services/search"
import { pagesToFind, parentOf, placeOf, type SettingsPageId, type SettingsPart } from "./map"
import type { SearchRow } from "./search-row"

const rows = (page: SettingsPageId, ...labels: (MessageKey | readonly [MessageKey, MessageKey])[]): SearchRow[] =>
  labels.map((l) => (typeof l === "string" ? { page, label: l } : { page, label: l[0], words: l[1] }))

export const SEARCH_ROWS: readonly SearchRow[] = [
  ...rows(
    "general",
    "settings.general.name.label",
    "settings.general.owner.label",
    ["settings.general.language.label", "settings.map.find.language"],
    ["settings.general.timeZone.label", "settings.map.find.timeZone"],
    "settings.general.weekStart.label",
    ["settings.general.timeFormat.label", "settings.map.find.timeFormat"],
    ["settings.weather.title", "settings.map.find.weather"],
    "settings.general.openOn.label",
    "settings.general.shortcuts.label",
  ),
  ...rows(
    "appearance",
    ["settings.appearance.look.title", "settings.map.find.look"],
    "settings.appearance.followSystem.label",
    "settings.appearance.frosted.label",
    "settings.appearance.blur",
    "settings.appearance.sidebarWidth.label",
  ),
  ...rows(
    "notifications",
    ["settings.notify.push.title", "settings.map.find.push"],
    "settings.notify.apps.label",
    "settings.notify.failed.label",
    "inbox.prefs.muted.title",
  ),
  ...rows(
    "accessibility",
    "settings.accessibility.profile.title",
    "settings.accessibility.mode.label",
    "settings.accessibility.view.label",
    "settings.accessibility.reading.title",
    "settings.accessibility.kept.title",
    ["settings.accessibility.density.label", "settings.map.find.density"],
    "settings.accessibility.contrast.label",
    ["settings.accessibility.reduceMotion.label", "settings.map.find.motion"],
    "settings.accessibility.fullResolution.label",
    ["settings.accessibility.captions.label", "settings.map.find.captions"],
    "settings.accessibility.visualAlerts.label",
  ),
  ...rows(
    "accessibility/keyboard",
    "settings.accessibility.releaseKey.label",
    "settings.accessibility.forwardTab.label",
    "settings.accessibility.keys.title",
  ),
  ...rows(
    "accessibility/voice",
    "settings.voice.cloud.label",
    "settings.voice.place.label",
    "settings.voice.mode.label",
    "settings.voice.endOfSpeech.label",
    "settings.voice.noiseSuppression.label",
    "settings.voice.speakReplies.label",
    "settings.voice.phrases.title",
  ),
  ...rows(
    "accessibility/fixes",
    "settings.accessibility.guessLabels.label",
    "settings.accessibility.recognize.label",
    "settings.accessibility.cloud.label",
    "settings.accessibility.fixes.title",
  ),
  ...rows(
    "account",
    ["settings.security.passkeys.title", "settings.map.find.passkeys"],
    ["settings.panel.security.password.title", "settings.map.find.password"],
    ["settings.security.recovery.title", "settings.map.find.recovery"],
    ["settings.security.sessions.title", "settings.map.find.sessions"],
    "settings.security.stay.label",
    "settings.panel.security.reveal.label",
  ),
  ...rows(
    "account/keys",
    "settings.access.mcp.title",
    "settings.access.tokens.title",
    "settings.access.lifetime.label",
    "agentp.mcp.endpoint",
  ),
  ...rows(
    "agents",
    ["approvals.work.label", "settings.map.find.work"],
    "approvals.read.label",
    "approvals.phone.label",
    "approvals.signIn.label",
    "approvals.send.label",
    ["approvals.spend.label", "settings.map.find.spend"],
    "approvals.delete.label",
    "inbox.prefs.always.title",
  ),
  ...rows(
    "agents/models",
    "agent.connections.label",
    "agentp.mcpServers.title",
    "agentp.setting.agent.enabled",
    "agentp.setting.agent.consent",
    "agentp.role.agent.label",
    "agentp.role.fast.label",
    "agentp.role.vision.label",
    "agentp.role.image.label",
    "agentp.role.embedding.label",
    "agentp.role.stt.label",
    "agentp.role.tts.label",
  ),
  ...rows(
    "agents/rules",
    "agent.rules.yours.title",
    "settings.general.parallel.label",
    ["agentp.setting.agent.dailyTokenBudget", "settings.map.find.budget"],
    ["settings.network.egress.reach.label", "settings.map.find.sites"],
    "settings.privacy.screenText.label",
    "settings.privacy.agentData.label",
    "settings.privacy.traces.keep.label",
    "settings.privacy.traces.size.label",
    "agentp.setting.agent.httpFetch",
    "agentp.setting.mcp.enabled",
    "agentp.setting.npm.registry",
  ),
  ...rows("system", "settings.system.phone", "settings.system.restart.label", [
    "settings.system.updates.looked",
    "settings.map.find.holes",
  ]),
  ...rows(
    "system/holes",
    ["settings.holes.check.label", "settings.map.find.holes"],
    ["settings.holes.agent.label", "settings.map.find.holes"],
  ),
  ...rows(
    "system/night",
    "settings.upkeep.every.label",
    "settings.upkeep.start.label",
    "settings.upkeep.hours.label",
    "settings.upkeep.phoneImage.label",
    "settings.upkeep.machines.label",
    "settings.upkeep.last.label",
  ),
  ...rows(
    "system/storage",
    "settings.storage.skillArtifacts.label",
    "settings.storage.runHistory.label",
    "settings.storage.threshold.label",
    ["settings.storage.free.label", "settings.map.find.free"],
    ["settings.danger.reset.label", "settings.map.find.erase"],
  ),
  ...rows("system/disks", ["disks.looked.label", "settings.map.find.disks"]),
  ...rows("components", "speech.hear.title", "speech.speak.title", "speech.versions.title", "speech.thanks.title"),
  ...rows("components/languages", ["speech.languages.add", "settings.map.find.languages"]),
  ...rows(
    "advanced",
    "settings.network.capture.label",
    "serverapps.switch.label",
    "settings.danger.export.label",
    "settings.danger.memory.label",
    "settings.about.licences.label",
  ),
  ...rows(
    "advanced/popcan",
    "settings.panel.link.receives.title",
    ["stats.switch.label", "settings.map.find.statistics"],
    "stats.erase.label",
    "linkid.words.row.label",
  ),
  ...rows("advanced/git", "settings.git.enable.label", "settings.git.port.label", "settings.git.fingerprint.label"),
  ...ADDRESS_ROWS,
  ...SERVICE_ROWS,
]

export interface Found {
  id: string
  page: SettingsPageId
  label: string
  /** Where it is, in words. */
  place: string
  /** Whether it is a row of the page and not the page itself. */
  row: boolean
}

const split = (text: string) =>
  text
    .toLowerCase()
    .split(/[^\p{L}\p{N}]+/u)
    .filter(Boolean)

/** Where a page is, in words: the group of a page of the map, the page above for one inside it. */
function above(page: SettingsPageId): string {
  const parent = parentOf(page)
  if (parent) return t(placeOf(parent).label)
  const { group } = placeOf(page)
  return group ? t(`settings.map.group.${group}`) : ""
}

function rank(label: string, words: readonly string[]): number {
  const parts = split(label)
  if (words.every((w) => parts.includes(w))) return 3
  return words.every((w) => parts.some((p) => p.startsWith(w))) ? 2 : 1
}

/** The pages and rows every word of the query stands for, those that carry it in their name first. */
export function findSettings(query: string, on: readonly SettingsPart[] = []): Found[] {
  const words = split(query)
  if (words.length === 0) return []
  const all = [
    ...pagesToFind(on).map((page) => ({
      found: { id: page, page, label: t(placeOf(page).label), place: above(page), row: false },
      words: t(placeOf(page).about),
    })),
    ...SEARCH_ROWS.map((r) => ({
      found: {
        id: `${r.page}#${r.label}`,
        page: r.page,
        label: t(r.label),
        place: t(placeOf(r.page).label),
        row: true,
      },
      words: r.words ? t(r.words) : "",
    })),
  ]
  return all
    .filter(({ found, words: more }) => {
      const parts = split(`${found.label} ${more}`)
      return words.every((w) => parts.some((p) => p.startsWith(w)))
    })
    .map(({ found }) => found)
    .toSorted((a, b) => rank(b.label, words) - rank(a.label, words))
}
