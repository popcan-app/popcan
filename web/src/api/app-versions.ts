import type { ServerAppVersions } from "./api.gen"
import { request } from "./request"

/** Whether the app updates by itself; undefined from a server that cannot do that. */
export const aloneOf = (found: ServerAppVersions): boolean | undefined =>
  (found as ServerAppVersions & { alone?: boolean }).alone

export function notesOf(version: ServerAppVersions["versions"][number]): string | undefined {
  const { notes } = version as typeof version & { notes?: string }
  return notes?.startsWith("https://") ? notes : undefined
}

export const serverAppsVersionsAlone = (app: string, alone: boolean): Promise<ServerAppVersions> =>
  request("PUT", `/api/v1/server-apps/${encodeURIComponent(app)}/versions/alone`, undefined, { alone })
