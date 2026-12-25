import type { StashSlot, StashSummary } from "../../api/api.gen"
import { t } from "../../i18n"

const fills: Readonly<Record<StashSlot["kind"], readonly StashSummary["kind"][]>> = {
  account: ["login"],
  secret: ["login", "key", "note"],
  card: ["card"],
}

export const SLOT_ENTRY_KINDS = ["login", "key", "note", "card"] as const

export const EMPTY = "none"

export function slotId(s: Pick<StashSlot, "key" | "profile">): string {
  return `${s.key}:${s.profile}`
}

export function emptySlots(slots: readonly StashSlot[]): number {
  return slots.filter((s) => !s.entry).length
}

export interface SlotOption {
  id: string
  kind: StashSummary["kind"]
  name: string
}

export const slotTakes = (slot: Pick<StashSlot, "kind">): readonly StashSummary["kind"][] => fills[slot.kind]

function option(e: { id: string; kind: StashSummary["kind"]; name: string; username?: string }): SlotOption {
  return { id: e.id, kind: e.kind, name: e.username ? `${e.name} · ${e.username}` : e.name }
}

export function slotOptions(slot: Pick<StashSlot, "kind" | "entry">, entries: readonly StashSummary[]): SlotOption[] {
  const out = entries.filter((e) => !e.unplaced && fills[slot.kind].includes(e.kind)).map(option)
  const own = slot.entry
  if (own && !out.some((o) => o.id === own.id)) out.unshift(option(own))
  return out
}

export function slotDetail(s: Pick<StashSlot, "skills" | "apps" | "sites" | "profile">): string {
  const parts = [
    s.skills.length > 0 ? s.skills.join(", ") : t("stash.slots.unused"),
    [...s.apps, ...s.sites].join(", "),
  ]
  if (s.profile > 0) parts.push(t("stash.slots.profile", { profile: s.profile }))
  return parts.filter(Boolean).join(" · ")
}
