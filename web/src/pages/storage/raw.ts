import type { BucketFile, BucketUpload } from "../../api/api.gen"
import { refusalOf } from "../../api/request"

const base = (bucket: string) => `/api/v1/buckets/${encodeURIComponent(bucket)}`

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

/** A file of a bucket as a download, or with `small` a little picture of it. */
export function fileUrl(bucket: string, name: string, small = false): string {
  const q = new URLSearchParams({ name })
  if (small) q.set("small", "true")
  return `${base(bucket)}/files/content?${q}`
}

export const lostUrl = (bucket: string) => `${base(bucket)}/move/back/list`

export const readFile = (bucket: string, name: string): Promise<ArrayBuffer> =>
  raw("GET", fileUrl(bucket, name)).then((res) => res.arrayBuffer())

export function putFile(bucket: string, name: string, file: Blob, over: boolean, signal: AbortSignal) {
  const q = new URLSearchParams({ name })
  if (file.type) q.set("type", file.type)
  if (over) q.set("over", "true")
  return raw("PUT", `${base(bucket)}/files/content?${q}`, file, signal).then((res) => res.json() as Promise<BucketFile>)
}

export const putPart = (bucket: string, id: string, at: number, part: Blob, signal: AbortSignal) =>
  raw("PATCH", `${base(bucket)}/uploads/${encodeURIComponent(id)}?at=${at}`, part, signal).then(
    (res) => res.json() as Promise<BucketUpload>,
  )
