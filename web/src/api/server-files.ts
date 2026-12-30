import type { ServerAppDataUpload, ServerAppPackage, ServerAppUpload } from "./api.gen"
import { refusalOf } from "./request"

const base = (app: string) => `/api/v1/server-apps/${encodeURIComponent(app)}`

async function raw(method: string, url: string, body?: Blob, signal?: AbortSignal): Promise<Response> {
  const res = await fetch(url, {
    method,
    headers: { "X-Popcan": "1", ...(body && { "Content-Type": "application/octet-stream" }) },
    body,
    credentials: "same-origin",
    signal,
  })
  if (!res.ok) throw await refusalOf(res)
  return res
}

/** The newest files of an app, packed. No password is in them. */
export const exportUrl = (app: string) => `${base(app)}/export`

/** Makes a draft of an app that was packed so. */
export const sendPackage = (app: string, packed: Blob): Promise<ServerAppPackage> =>
  raw("POST", `${base(app)}/import`, packed).then((res) => res.json() as Promise<ServerAppPackage>)

export function ownFileUrl(app: string, path: string, version = ""): string {
  const q = new URLSearchParams({ path })
  if (version) q.set("version", version)
  return `${base(app)}/files/content?${q}`
}

/** One of the owner's own files beside a compose file, as text. */
export const readOwnFile = (app: string, path: string, version?: string): Promise<string> =>
  raw("GET", ownFileUrl(app, path, version)).then((res) => res.text())

/** Sends a file for a change to come. */
export const sendOwnFile = (app: string, body: Blob): Promise<ServerAppUpload> =>
  raw("POST", `${base(app)}/files/uploads`, body).then((res) => res.json() as Promise<ServerAppUpload>)

/** Sends the next part of a large file into the folder of an app. */
export const sendDataPart = (
  app: string,
  id: string,
  at: number,
  part: Blob,
  signal?: AbortSignal,
): Promise<ServerAppDataUpload> =>
  raw("PATCH", `${base(app)}/data/uploads/${encodeURIComponent(id)}?at=${at}`, part, signal).then(
    (res) => res.json() as Promise<ServerAppDataUpload>,
  )
