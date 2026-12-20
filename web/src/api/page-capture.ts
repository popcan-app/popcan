import type { PageAnswer } from "./api.gen"
import { ApiError } from "./request"

/** The largest picture the server keeps, as assets.MaxBytes. */
export const MAX_PICTURE = 8 << 20

/** The largest picture the panel reads to scale it down before it is sent. */
export const MAX_SOURCE = 64 << 20

export interface CaptureTarget {
  skill: string
  name: string
  params?: string
  action: string
  key: string
}

export function captureUrl({ skill, name, params, action, key }: CaptureTarget): string {
  const q = new URLSearchParams({ action, key })
  if (params) q.set("params", params)
  return `/api/v1/pages/${encodeURIComponent(skill)}/${encodeURIComponent(name)}/capture?${q}`
}

/** Sends a picture to the capture block of a page; the server checks its bytes, not its type. */
export async function sendCapture(to: CaptureTarget, picture: Blob, signal?: AbortSignal): Promise<PageAnswer> {
  const res = await fetch(captureUrl(to), {
    method: "POST",
    headers: { "X-Popcan": "1", Accept: "application/json", "Content-Type": "application/octet-stream" },
    body: picture,
    credentials: "same-origin",
    signal,
  })
  if (!res.ok) throw new ApiError(res.status, res.statusText)
  return (await res.json()) as PageAnswer
}
