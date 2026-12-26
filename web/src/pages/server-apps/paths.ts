import { match } from "../../lib/router"

export const SERVER_PATH = "/apps/server"
export const ADD_PATH = "/apps/server/add"
export const AREA_PATH = "/apps/server/settings"

export const PARTS = ["change", "settings", "log", "file", "copies", "versions", "move"] as const
export type Part = (typeof PARTS)[number]

export type ServerView =
  | { kind: "list" }
  | { kind: "add" }
  | { kind: "area" }
  | { kind: "app"; app: string; part: Part | undefined }

export const serverAppPath = (app: string, part?: Part) =>
  `${SERVER_PATH}/app/${encodeURIComponent(app)}${part ? `/${part}` : ""}`

/** What of the apps on the server an address shows; nothing when it is of the apps on the phone. */
export function serverViewOf(location: string): ServerView | undefined {
  if (match(SERVER_PATH, location)) return { kind: "list" }
  if (match(ADD_PATH, location)) return { kind: "add" }
  if (match(AREA_PATH, location)) return { kind: "area" }
  const found = match("/apps/server/app/:server/:part", location) ?? match("/apps/server/app/:server", location)
  const app = found?.params["server"]
  return app ? { kind: "app", app, part: PARTS.find((p) => p === found.params["part"]) } : undefined
}
