import type { ServerAppChange, ServerAppCopy, ServerAppDetail, ServerAppInclude } from "../../api/api.gen"
import { locale, t } from "../../i18n"
import { bytes } from "../../lib/format"
import { listed } from "../machines/model"
import { needsTick, roomFor } from "./model"

/** What the owner wants on or off, by id. What is not here stays as it is. */
export type Uses = Readonly<Record<string, boolean>>

type Include = readonly ServerAppInclude[]

const ID = /^[a-z][a-z0-9_]{0,30}$/

export const eitherOf = (names: readonly string[]): string =>
  new Intl.ListFormat(locale, { type: "disjunction" }).format(names)

export const nameOfPart = (all: Include, id: string): string => all.find((x) => x.id === id)?.name ?? id

/** All of them as they would be. */
export const withUses = (all: Include, uses: Uses): ServerAppInclude[] =>
  all.map((x) => ({ ...x, use: (Object.hasOwn(uses, x.id) ? uses[x.id] : undefined) ?? x.use }))

const lacks = (all: Include, x: ServerAppInclude) =>
  x.use && x.needs.length > 0 && !all.some((o) => o.use && x.needs.includes(o.id))

/** Those that are on while nothing they need is. */
export const unmetOf = (all: Include): ServerAppInclude[] => all.filter((x) => lacks(all, x))

/** Those that cannot stay on, also because of each other. */
export function falloutOf(all: Include): ServerAppInclude[] {
  const gone = unmetOf(all)
  if (gone.length === 0) return []
  return [...gone, ...falloutOf(all.map((x) => (gone.some((g) => g.id === x.id) ? { ...x, use: false } : x)))]
}

export const needsText = (all: Include, x: ServerAppInclude): string =>
  eitherOf(x.needs.map((id) => nameOfPart(all, id)))

export const unmetText = (all: Include, x: ServerAppInclude): string =>
  t("serverapps.include.unmet", { name: x.name, names: needsText(all, x) })

/** What was said for one choice, for another one. */
export const sumFor = (base: number, was: Include, now: Include, of: "memory" | "download"): number =>
  was.reduce((sum, x) => {
    const use = now.find((n) => n.id === x.id)?.use ?? x.use
    return use === x.use ? sum : use ? sum + x[of] : Math.max(0, sum - x[of])
  }, base)

export function sumText(memory: number, download: number, free = 0): string {
  const sum =
    download > 0
      ? t("serverapps.include.sumDownload", { memory: bytes(memory), download: bytes(download) })
      : t("serverapps.include.sum", { memory: bytes(memory) })
  const room = roomFor(memory, free)
  return room === "unknown" || room === "none" ? sum : `${sum} ${t("serverapps.include.free", { free: bytes(free) })}`
}

/** What a change switches on or off in an app that is installed. */
export const flipsOf = (runs: Include, next: Include): ServerAppInclude[] =>
  next.filter((x) => x.use !== (runs.find((r) => r.id === x.id)?.use ?? false))

function roomText(x: ServerAppInclude): string {
  const [download, memory] = [bytes(x.download), bytes(x.memory)]
  if (x.download > 0 && x.memory > 0) return t("serverapps.include.onBoth", { download, memory })
  if (x.download > 0) return t("serverapps.include.onDownload", { download })
  return x.memory > 0 ? t("serverapps.include.onMemory", { memory }) : ""
}

export function flipText(x: ServerAppInclude, all: Include): string {
  if (x.use) return [roomText(x), t("serverapps.include.onStops")].filter(Boolean).join(" ")
  const others = all.some((o) => o.use && o.needs.includes(x.id))
  return [t("serverapps.include.off"), others && t("serverapps.include.offOthers")].filter(Boolean).join(" ")
}

const SAID: ReadonlySet<string> = new Set(["service-added", "service-removed", "memory"])

/** Whether the words of a switch say this change already. A program of a file nobody checked is never passed over. */
export const isSaid = (c: ServerAppChange, flips: Include, checked: boolean): boolean =>
  SAID.has(c.what) &&
  (checked || c.what === "memory" || !needsTick(c)) &&
  flips.some((x) => x.services.includes(c.service))

/** The choice as a check and a draft take it. */
export const wishFor = (uses: Uses): { parts?: Record<string, boolean> } =>
  Object.keys(uses).length > 0 ? { parts: { ...uses } } : {}

const repository = (image: string) => image.split("@")[0]?.split("/").at(-1)?.split(":")[0] ?? ""

/** What is on now and was not in a copy, by the programs that copy names. */
export function offIn(copy: Pick<ServerAppCopy, "images">, detail: Pick<ServerAppDetail, "include" | "services">) {
  if (copy.images.length === 0) return []
  const had = new Set(copy.images.map(repository))
  return detail.include.filter((x) => {
    const runs = detail.services.filter((s) => x.services.includes(s.name))
    return x.use && runs.length > 0 && runs.every((s) => !had.has(repository(s.image)))
  })
}

/** The choice of the owner for an agent. It names ids, since the names are words of whoever wrote the file. */
export function choiceText(first: Include, uses: Uses): string {
  const flips = flipsOf(first, withUses(first, uses))
  const ids = (use: boolean) => flips.filter((x) => x.use === use && ID.test(x.id)).map((x) => x.id)
  const [on, off] = [ids(true), ids(false)]
  return [
    on.length > 0 && t("serverapps.include.wishOn", { ids: listed(on) }),
    off.length > 0 && t("serverapps.include.wishOff", { ids: listed(off) }),
  ]
    .filter(Boolean)
    .join(" ")
}

/** The switches an address asks for. */
export function usesIn(query: URLSearchParams): Uses {
  const of = (key: string, use: boolean) =>
    (query.get(key) ?? "")
      .split(",")
      .filter((id) => ID.test(id))
      .map((id) => [id, use] as const)
  return Object.fromEntries([...of("on", true), ...of("off", false)])
}
