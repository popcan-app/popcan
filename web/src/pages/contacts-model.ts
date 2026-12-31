import type {
  ContactAppAccess,
  ContactApps,
  ContactDuplicate,
  ContactItem,
  ContactSyncStatus,
  ContactValue,
  ContactVisibilityInput,
} from "../api/api.gen"
import type { MessageKey } from "../i18n"
import { normalizePeer } from "./numbers/numbers-model"

export type Tab = "people" | "access"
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
  sync: ContactSyncStatus | undefined,
  contact: Pick<ContactItem, "source">,
  name: string,
): CardDevice[] {
  if (!sync?.supported) return []
  return [{ id: "phone", name, kind: "phone", synced: contact.source === "device" }]
}

export interface AppRow {
  id: string
  app: ContactAppAccess
}

export function appRows(apps: ContactApps | undefined): AppRow[] {
  return (apps?.apps ?? []).map((app) => ({ id: app.package, app }))
}

export function notReady(apps: ContactApps | undefined): boolean {
  return Boolean(apps?.supported && !apps.ready)
}

export function visibilityInput(
  mode: AppMode,
  groups: readonly string[],
  contacts: readonly string[],
): ContactVisibilityInput {
  if (mode !== "some") return { mode }
  return { mode, groups: [...new Set(groups)].slice(0, 500), contacts: [...new Set(contacts)].slice(0, 10000) }
}

export function updateApp(apps: ContactApps, next: ContactAppAccess): ContactApps {
  return {
    ...apps,
    apps: apps.apps.map((a) => (a.package === next.package ? { ...a, ...next, label: a.label } : a)),
  }
}

export type AuditAction =
  | { kind: "read"; what: "list" | "get" | "export" | "duplicates" }
  | { kind: "visibility"; mode: AppMode; pkg: string }
  | { kind: "merge"; keep: string; drop: string }
  | { kind: "other" }

export function auditAction(e: { action: string; target: string }): AuditAction {
  const [head, tail] = e.action.split(".", 2)
  if (head === "read" && (tail === "list" || tail === "get" || tail === "export" || tail === "duplicates")) {
    return { kind: "read", what: tail }
  }
  if (head === "visibility" && (appModes as readonly string[]).includes(tail ?? "")) {
    return { kind: "visibility", mode: tail as AppMode, pkg: e.target.trim() }
  }
  if (head === "merge") {
    const [keep = "", drop = ""] = e.target.split(" ", 2)
    return { kind: "merge", keep, drop }
  }
  return { kind: "other" }
}

/** The labels of the lines that were typed: of the same value, or of the same line when none was added or taken away. */
export function keepLabels(lines: string[], old: readonly ContactValue[]): ContactValue[] {
  return lines.map((value, i) => ({
    value,
    label: (old.find((o) => o.value === value) ?? (lines.length === old.length ? old[i] : undefined))?.label,
  }))
}
