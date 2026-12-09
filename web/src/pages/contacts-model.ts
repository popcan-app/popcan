import type {
  ContactAppAccess,
  ContactDeviceApps,
  ContactDuplicate,
  ContactItem,
  ContactSyncDevice,
  ContactVisibilityInput,
} from "../api/api.gen"
import type { MessageKey } from "../i18n"
import { normalizePeer } from "./sip-model"

export type Tab = "people" | "calls" | "access"
export type ReadLevel = "none" | "some" | "all"
export type AppMode = ContactAppAccess["mode"]
export type ConflictRule = "popcan" | "device" | "newest"
export type ClientKind = "agent" | "token" | "task"

export const readLevels: readonly ReadLevel[] = ["none", "some", "all"]
export const appModes: readonly AppMode[] = ["all", "none", "some"]
export const conflictRules: readonly ConflictRule[] = ["popcan", "newest", "device"]
export const clientKinds: readonly ClientKind[] = ["agent", "token", "task"]

export const accessSetting = (k: ClientKind) => `contacts.access.${k}`

export function clientSettable(k: string): k is "token" {
  return k === "token"
}

const phoneLabels: Readonly<Record<string, MessageKey>> = {
  mobile: "contacts.label.mobile",
  home: "contacts.label.home",
  work: "contacts.label.work",
  fax: "contacts.label.fax",
  pager: "contacts.label.pager",
  main: "contacts.label.main",
  other: "contacts.label.other",
  work_mobile: "contacts.label.workMobile",
  work_pager: "contacts.label.workPager",
  callback: "contacts.label.callback",
  car: "contacts.label.car",
  company_main: "contacts.label.companyMain",
  isdn: "contacts.label.isdn",
  radio: "contacts.label.radio",
  telex: "contacts.label.telex",
  tty_tdd: "contacts.label.ttyTdd",
  assistant: "contacts.label.assistant",
  mms: "contacts.label.mms",
}

export function phoneLabelKey(label: string): MessageKey | undefined {
  return Object.hasOwn(phoneLabels, label) ? phoneLabels[label] : undefined
}

export function contactForPeer(items: readonly Pick<ContactItem, "id" | "phones">[], peer: string): string | undefined {
  const want = normalizePeer(peer)
  if (!want) return undefined
  return items.find((c) => c.phones.some((p) => normalizePeer(p.value) === want))?.id
}

export function primaryPeer(phones: readonly { value: string }[]): string | undefined {
  for (const p of phones) {
    const n = normalizePeer(p.value)
    if (n) return n
  }
  return undefined
}
export const labelsSetting = "contacts.access.labels"
export const conflictSetting = "contacts.conflictRule"

export function readLevel(v: string): ReadLevel {
  return (readLevels as readonly string[]).includes(v) ? (v as ReadLevel) : "none"
}

export function conflictRule(v: string): ConflictRule {
  return (conflictRules as readonly string[]).includes(v) ? (v as ConflictRule) : "newest"
}

export function parseLabels(raw: string): string[] {
  const out: string[] = []
  for (const part of raw.split(",")) {
    const l = part.trim().replace(/\s+/g, " ").slice(0, 60)
    if (l && !out.includes(l) && out.length < 50) out.push(l)
  }
  return out
}

export function joinLabels(labels: readonly string[]): string {
  return parseLabels(labels.join(",")).join(", ")
}

export function duplicatesOf(dups: readonly ContactDuplicate[]): Map<string, string> {
  const out = new Map<string, string>()
  for (const d of dups) {
    if (!out.has(d.id)) out.set(d.id, d.other)
    if (!out.has(d.other)) out.set(d.other, d.id)
  }
  return out
}

export interface CardDevice {
  id: string
  name: string
  kind?: "phone" | "tablet"
  synced: boolean
}

export function cardDevices(
  devices: readonly ContactSyncDevice[],
  contact: Pick<ContactItem, "devices">,
): CardDevice[] {
  return devices
    .filter((d) => d.supported)
    .map((d) => ({
      id: d.id,
      name: d.name || d.id,
      kind: d.kind === "tablet" ? "tablet" : "phone",
      synced: contact.devices.includes(d.id),
    }))
}

export function deviceName(devices: readonly ContactSyncDevice[], id: string): string {
  return devices.find((d) => d.id === id)?.name || id
}

export function visibilityDevices(devices: readonly ContactSyncDevice[]): ContactSyncDevice[] {
  return devices.filter((d) => d.visibility && d.connected)
}

export const rowSep = "\u0000"

export function rowId(device: string, pkg: string): string {
  return `${device}${rowSep}${pkg}`
}

export function splitRowId(id: string): { device: string; pkg: string } | undefined {
  const i = id.indexOf(rowSep)
  if (i <= 0 || i === id.length - 1) return undefined
  return { device: id.slice(0, i), pkg: id.slice(i + 1) }
}

export interface AppRow {
  id: string
  device: string
  deviceName: string
  app: ContactAppAccess
}

export function appRows(
  devices: readonly ContactSyncDevice[],
  apps: readonly ContactDeviceApps[],
  filter: string,
): AppRow[] {
  const out: AppRow[] = []
  for (const d of apps) {
    if (filter !== "all" && d.device !== filter) continue
    for (const a of d.apps) {
      out.push({ id: rowId(d.device, a.package), device: d.device, deviceName: deviceName(devices, d.device), app: a })
    }
  }
  return out
}

export function notReady(apps: readonly ContactDeviceApps[], filter: string): boolean {
  return apps.some((d) => d.supported && !d.ready && (filter === "all" || d.device === filter))
}

export function visibilityInput(
  mode: AppMode,
  groups: readonly string[],
  contacts: readonly string[],
): ContactVisibilityInput {
  if (mode !== "some") return { mode }
  return { mode, groups: [...new Set(groups)].slice(0, 500), contacts: [...new Set(contacts)].slice(0, 10000) }
}

export function updateApp(
  apps: readonly ContactDeviceApps[],
  device: string,
  next: ContactAppAccess,
): ContactDeviceApps[] {
  return apps.map((d) =>
    d.device !== device
      ? d
      : { ...d, apps: d.apps.map((a) => (a.package === next.package ? { ...a, ...next, label: a.label } : a)) },
  )
}

export type AuditAction =
  | { kind: "read"; what: "list" | "get" | "export" | "duplicates" }
  | { kind: "visibility"; mode: AppMode; device: string; pkg: string }
  | { kind: "merge"; keep: string; drop: string }
  | { kind: "other" }

export function auditAction(e: { action: string; target: string }): AuditAction {
  const [head, tail] = e.action.split(".", 2)
  if (head === "read" && (tail === "list" || tail === "get" || tail === "export" || tail === "duplicates")) {
    return { kind: "read", what: tail }
  }
  if (head === "visibility" && (appModes as readonly string[]).includes(tail ?? "")) {
    const [device = "", pkg = ""] = e.target.split(" ", 2)
    return { kind: "visibility", mode: tail as AppMode, device, pkg }
  }
  if (head === "merge") {
    const [keep = "", drop = ""] = e.target.split(" ", 2)
    return { kind: "merge", keep, drop }
  }
  return { kind: "other" }
}

export function syncedDevices(devices: readonly ContactSyncDevice[]): number {
  return devices.filter((d) => d.supported && d.enabled).length
}
