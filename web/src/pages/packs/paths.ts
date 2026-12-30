import { match } from "../../lib/router"

export const COMMUNITY = "community"
export const PACKS_PATH = "/apps/packs"
export const SOURCES_PATH = "/apps/packs/sources"
export const WRITE_PATH = "/apps/packs/write"

export type PacksView =
  | { kind: "list"; query: string }
  | { kind: "sources" }
  | { kind: "write" }
  | { kind: "share"; share: string }
  | { kind: "pack"; source: string; pack: string }

export const packsPath = (query = "") =>
  query.trim() ? `${PACKS_PATH}?${new URLSearchParams({ q: query })}` : PACKS_PATH

export const packPath = (source: string, pack: string) =>
  `${PACKS_PATH}/${encodeURIComponent(source)}/${encodeURIComponent(pack)}`

export const sharePath = (share: string) => `${PACKS_PATH}/share/${encodeURIComponent(share)}`

/** What of the packs an address shows; nothing when it is of something else in Apps. */
export function packsViewOf(location: string): PacksView | undefined {
  const list = match(PACKS_PATH, location)
  if (list) return { kind: "list", query: list.query.get("q") ?? "" }
  if (match(SOURCES_PATH, location)) return { kind: "sources" }
  if (match(WRITE_PATH, location)) return { kind: "write" }
  const share = match("/apps/packs/share/:share", location)?.params["share"]
  if (share) return { kind: "share", share }
  const { source, pack } = match("/apps/packs/:source/:pack", location)?.params ?? {}
  return source && pack ? { kind: "pack", source, pack } : undefined
}
