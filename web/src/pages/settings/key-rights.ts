import type { MessageKey } from "../../i18n"
import { MCP_SCOPE } from "./model"

/** Everything a key can be given, by the part of Popcan it opens. */
export const RIGHT_AREAS = {
  inbox: ["inbox.read", "inbox.write"],
  stash: ["stash.read", "stash.write"],
  wallet: ["wallet.read", "wallet.write"],
  calendar: ["calendar.read", "calendar.write"],
  contacts: ["contacts.read", "contacts.write"],
  phone: ["devices.read", "devices.control", "devices.shell"],
  skills: ["skills.read", "skills.run", "skills.draft", "skills.write", "packs.read", "packs.write"],
  tasks: ["tasks.read", "tasks.write", "tasks.run"],
  agent: ["agent.read", "agent.chat"],
  widgets: ["widgets.read", "widgets.write"],
  backups: ["backups.read", "backups.write"],
  traffic: ["traffic.read", "traffic.write"],
  network: ["network.read", "network.write"],
  data: ["data.read", "data.write"],
  settings: ["settings.read", "settings.write", "shell.read"],
  web: [MCP_SCOPE, "net.fetch", "models.use", "usage.read"],
  popcan: ["link.read", "link.write"],
} as const

export type RightArea = keyof typeof RIGHT_AREAS
export type Right = (typeof RIGHT_AREAS)[RightArea][number]

export const AREA_IDS = Object.keys(RIGHT_AREAS) as RightArea[]
export const RIGHTS: readonly Right[] = AREA_IDS.flatMap((a): readonly Right[] => RIGHT_AREAS[a])

const CAREFUL: ReadonlySet<Right> = new Set<Right>([
  "stash.read",
  "stash.write",
  "settings.write",
  "backups.write",
  "traffic.read",
  "skills.write",
  "devices.control",
  "devices.shell",
  "net.fetch",
])

export const careful = (right: Right): boolean => CAREFUL.has(right)

/** The rights most programs need, some of them two at once. */
export const USUAL = [
  { id: "mcp", rights: [MCP_SCOPE] },
  { id: "skills", rights: ["skills.run"] },
  { id: "agent", rights: ["agent.chat"] },
  { id: "wallet", rights: ["wallet.read"] },
  { id: "calendar", rights: ["calendar.read", "calendar.write"] },
  { id: "contacts", rights: ["contacts.read"] },
  { id: "phone", rights: ["devices.read", "devices.control"] },
  { id: "stash", rights: ["stash.read"] },
] as const satisfies readonly { id: string; rights: readonly Right[] }[]

export const FIRST_RIGHTS: readonly Right[] = [MCP_SCOPE, "skills.run", "agent.chat"]

export function withRights(picked: readonly Right[], change: readonly Right[], on: boolean): Right[] {
  return RIGHTS.filter((r) => (change.includes(r) ? on : picked.includes(r)))
}

export const rightKey = (right: string): MessageKey | undefined =>
  right === "widgets.picture" || RIGHTS.some((r) => r === right)
    ? (`settings.panel.scope.${right as Right | "widgets.picture"}` as const)
    : undefined
