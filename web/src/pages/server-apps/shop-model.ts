import type {
  ServerApp,
  ServerAppCheck,
  ServerAppMore,
  ServerAppOffer,
  ServerAppRoom,
  ServerJob,
  ServerShelfCategory,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { bytes } from "../../lib/format"
import { askedOf, canOpen, roomFor, works } from "./model"

const OF = {
  watch: ["media"],
  listen: ["music"],
  read: ["notes", "reading"],
  files: ["files", "downloads"],
  home: ["home", "life", "passwords", "games"],
  work: ["work", "ai"],
} as const satisfies Record<string, readonly string[]>

export type Kind = "all" | keyof typeof OF

export const KINDS = ["all", "watch", "listen", "read", "files", "home", "work"] as const satisfies readonly Kind[]

export const kindOf = (id: string | null): Kind => KINDS.find((k) => k === id) ?? "all"

export type Found = ServerAppOffer | ServerAppMore

const isOf = (category: string, kind: Kind) => kind === "all" || OF[kind].some((c: string) => c === category)

const plain = (text: string) => text.normalize("NFD").replaceAll(/\p{M}/gu, "").toLowerCase()

/** The apps of a kind that have every word of the query, those with it in their name first. */
export function findApps<T extends Found>(
  apps: readonly T[],
  query: string,
  kind: Kind,
  categories: readonly ServerShelfCategory[] = [],
): T[] {
  const of = apps.filter((a) => isOf(a.category, kind))
  const wanted = plain(query).split(/\s+/).filter(Boolean)
  if (wanted.length === 0) return of
  const words = new Map(categories.map((c) => [c.id, c.words.join(" ")]))
  const has = (text: string) => wanted.every((w) => text.includes(w))
  const found = of.filter((a) =>
    has(plain([a.title, a.text, ...a.words, ...a.replaces, words.get(a.category) ?? ""].join(" "))),
  )
  const named = (a: T) => Number(has(plain(a.title)))
  return found.toSorted((a, b) => named(b) - named(a))
}

export type Lack = "broken" | ServerAppOffer["missing"][number]

/** Why an app cannot be installed. With several servers another one may have the room. */
export function lackOf(a: Pick<Found, "missing"> & { broken?: boolean }, several: boolean): Lack | undefined {
  if (a.broken) return "broken"
  if (a.missing.includes("secure")) return "secure"
  return several ? undefined : a.missing[0]
}

export function lackText(a: Found, lack: Lack, room: ServerAppRoom): string {
  const need = lack === "memory" ? a.memory : lack === "disk" && "disk" in a ? a.disk : 0
  const free = lack === "memory" ? room.memory : room.disk
  if (need > 0 && free > 1)
    return t(lack === "memory" ? "serverapps.shop.needMemory" : "serverapps.shop.needDisk", {
      need: bytes(need),
      free: bytes(free),
    })
  return t(lack === "broken" ? "serverapps.offer.broken" : `serverapps.offer.missing.${lack}`)
}

/** What the one button of an app in a list does. */
export type Standing = "none" | "works" | "open" | "update" | "look"

export function standingOf(app: ServerApp | undefined): Standing {
  if (!app) return "none"
  if (works(app.job)) return "works"
  if (!canOpen(app)) return "look"
  return app.newer ? "update" : "open"
}

/** How much of the download is there, in percent; nothing while no bytes are counted. */
export const percentOf = (job: Pick<ServerJob, "step" | "bytes" | "total">): number | null =>
  job.step === "pull" && job.total > 0 ? Math.min(100, Math.floor((100 * job.bytes) / job.total)) : null

/** Whether nothing has to be asked or said before an app is installed. */
export function asksNothing({ plan, unanswered, secrets, places, seats, room, storage }: ServerAppCheck): boolean {
  if (storage && storage.asks.length > 0) return false
  if (seats && seats.length > 1) return false
  if (!plan || plan.wishes.length > 0 || unanswered.length > 0 || places.length > 0) return false
  const fits = roomFor(plan.memory, room.memory)
  return askedOf(secrets).length === 0 && fits !== "full" && fits !== "none"
}
