import { match } from "../../lib/router"
import { usesIn, type Uses } from "./include-model"
import type { Kind } from "./shop-model"

/** The shop, where the apps on the server begin. */
export const SERVER_PATH = "/apps/server"
export const MINE_PATH = "/apps/server/mine"
export const FILE_PATH = "/apps/server/file"
export const AREA_PATH = "/apps/server/settings"
export const SHARED_PATH = "/apps/server/shared"

export const PARTS = [
  "change",
  "settings",
  "log",
  "file",
  "history",
  "data",
  "copies",
  "versions",
  "move",
  "open",
  "include",
] as const
export type Part = (typeof PARTS)[number]

export type ServerView =
  | { kind: "shop"; query: string; of: string | null }
  | { kind: "mine" }
  | { kind: "offer"; app: string; checked: boolean }
  | { kind: "file" }
  | { kind: "area" }
  | { kind: "shared" }
  | { kind: "away"; id: string }
  | { kind: "app"; app: string; part: Part | undefined; uses?: Uses }

export const serverAppPath = (app: string, part?: Part) =>
  `${SERVER_PATH}/app/${encodeURIComponent(app)}${part ? `/${part}` : ""}`

/** Where parts of an app are switched on and off, with what is pressed already. */
export function includePath(app: string, uses: Uses = {}): string {
  const of = (use: boolean) => Object.keys(uses).filter((id) => uses[id] === use)
  const said = [["on", of(true)] as const, ["off", of(false)] as const].flatMap(([k, ids]) =>
    ids.length > 0 ? [`${k}=${ids.join(",")}`] : [],
  )
  return [serverAppPath(app, "include"), ...(said.length > 0 ? [said.join("&")] : [])].join("?")
}

/** Where a press on an app leads: into its page, or to the list of its pages. */
export const openAt = (app: { id: string; pages: readonly unknown[] }) =>
  serverAppPath(app.id, app.pages.length === 0 ? "open" : undefined)

/** An app that was put away. */
export const awayPath = (id: string) => `${SERVER_PATH}/away/${encodeURIComponent(id)}`

/** An app of the shop before it is installed: one Popcan checked, or one of the public list. */
export const offerPath = (app: string, checked = true) =>
  `${SERVER_PATH}/${checked ? "shop" : "more"}/${encodeURIComponent(app)}`

export function shopPath(query: string, kind: Kind): string {
  const said = new URLSearchParams()
  if (query) said.set("q", query)
  if (kind !== "all") said.set("kind", kind)
  const text = said.toString()
  return text ? `${SERVER_PATH}?${text}` : SERVER_PATH
}

/** What of the apps on the server an address shows; nothing when it is of the apps on the phone. */
export function serverViewOf(location: string): ServerView | undefined {
  const shop = match(SERVER_PATH, location)
  if (shop) return { kind: "shop", query: shop.query.get("q") ?? "", of: shop.query.get("kind") }
  if (match(MINE_PATH, location)) return { kind: "mine" }
  const checked = match("/apps/server/shop/:offer", location)?.params["offer"]
  if (checked) return { kind: "offer", app: checked, checked: true }
  const more = match("/apps/server/more/:offer", location)?.params["offer"]
  if (more) return { kind: "offer", app: more, checked: false }
  if (match(FILE_PATH, location)) return { kind: "file" }
  if (match(AREA_PATH, location)) return { kind: "area" }
  if (match(SHARED_PATH, location)) return { kind: "shared" }
  const away = match("/apps/server/away/:away", location)?.params["away"]
  if (away) return { kind: "away", id: away }
  const found = match("/apps/server/app/:server/:part", location) ?? match("/apps/server/app/:server", location)
  const app = found?.params["server"]
  if (!app) return undefined
  const part = PARTS.find((p) => p === found.params["part"])
  return { kind: "app", app, part, ...(part === "include" && { uses: usesIn(found.query) }) }
}
