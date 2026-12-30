import { match } from "../../lib/router"

export const SERVER_PATH = "/apps/server"
export const ADD_PATH = "/apps/server/add"
export const FILE_PATH = "/apps/server/file"
export const AREA_PATH = "/apps/server/settings"
export const SHARED_PATH = "/apps/server/shared"

export const PARTS = ["change", "settings", "log", "file", "copies", "versions", "move", "open"] as const
export type Part = (typeof PARTS)[number]

export type ServerView =
  | { kind: "list" }
  | { kind: "add" }
  | { kind: "offer"; app: string }
  | { kind: "file" }
  | { kind: "area" }
  | { kind: "shared" }
  | { kind: "app"; app: string; part: Part | undefined }

export const serverAppPath = (app: string, part?: Part) =>
  `${SERVER_PATH}/app/${encodeURIComponent(app)}${part ? `/${part}` : ""}`

/** A checked app before it is installed. */
export const offerPath = (app: string) => `${ADD_PATH}/${encodeURIComponent(app)}`

/** What of the apps on the server an address shows; nothing when it is of the apps on the phone. */
export function serverViewOf(location: string): ServerView | undefined {
  if (match(SERVER_PATH, location)) return { kind: "list" }
  if (match(ADD_PATH, location)) return { kind: "add" }
  const offer = match("/apps/server/add/:offer", location)?.params["offer"]
  if (offer) return { kind: "offer", app: offer }
  if (match(FILE_PATH, location)) return { kind: "file" }
  if (match(AREA_PATH, location)) return { kind: "area" }
  if (match(SHARED_PATH, location)) return { kind: "shared" }
  const found = match("/apps/server/app/:server/:part", location) ?? match("/apps/server/app/:server", location)
  const app = found?.params["server"]
  return app ? { kind: "app", app, part: PARTS.find((p) => p === found.params["part"]) } : undefined
}
