import { ApiError } from "./request"

export function fileContentUrl(
  path: string,
  opts: { size?: number; overwrite?: boolean; profile?: number } = {},
): string {
  const q = new URLSearchParams({ path })
  if (opts.size !== undefined) q.set("size", String(opts.size))
  if (opts.overwrite) q.set("overwrite", "true")
  if (opts.profile) q.set("profile", String(opts.profile))
  return `/api/v1/files/content?${q}`
}

export interface FileStart {
  bytes: ArrayBuffer
  /** Names this version of the file, for a save that must not replace another one. */
  version: string
}

export async function readFileStart(path: string, size: number, signal?: AbortSignal, profile = 0): Promise<FileStart> {
  const res = await fetch(fileContentUrl(path, { size, profile }), { credentials: "same-origin", signal })
  if (!res.ok) throw new ApiError(res.status, res.statusText)
  return { bytes: await res.arrayBuffer(), version: res.headers.get("ETag") ?? "" }
}

export function downloadUrl(url: string): void {
  const a = document.createElement("a")
  a.href = url
  a.download = ""
  a.rel = "noopener"
  a.click()
}

export function downloadFile(path: string, profile = 0): void {
  downloadUrl(fileContentUrl(path, { profile }))
}

export interface FileUpload {
  done: Promise<void>
  abort: () => void
}

/** With a version the file is replaced only while it is still that one; the server answers 412 when it is not. */
export function uploadFile(
  path: string,
  file: Blob,
  overwrite: boolean,
  onProgress: (fraction: number) => void,
  version?: string,
): FileUpload {
  const xhr = new XMLHttpRequest()
  const done = new Promise<void>((resolve, reject) => {
    xhr.open("PUT", fileContentUrl(path, { overwrite }))
    xhr.setRequestHeader("X-Popcan", "1")
    xhr.setRequestHeader("Content-Type", "application/octet-stream")
    if (version) xhr.setRequestHeader("If-Match", version)
    xhr.upload.addEventListener("progress", (e) => {
      if (e.lengthComputable && e.total > 0) onProgress(e.loaded / e.total)
    })
    xhr.addEventListener("load", () => {
      if (xhr.status >= 200 && xhr.status < 300) resolve()
      else reject(new ApiError(xhr.status, xhr.statusText))
    })
    xhr.addEventListener("error", () => reject(new ApiError(0, "network error")))
    xhr.addEventListener("abort", () => reject(new ApiError(0, "aborted")))
    xhr.send(file)
  })
  return { done, abort: () => xhr.abort() }
}
