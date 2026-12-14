import { ApiError } from "./request"

export function fileContentUrl(path: string, opts: { size?: number; overwrite?: boolean } = {}): string {
  const q = new URLSearchParams({ path })
  if (opts.size !== undefined) q.set("size", String(opts.size))
  if (opts.overwrite) q.set("overwrite", "true")
  return `/api/v1/files/content?${q}`
}

export async function readFileStart(path: string, size: number, signal?: AbortSignal): Promise<ArrayBuffer> {
  const res = await fetch(fileContentUrl(path, { size }), { credentials: "same-origin", signal })
  if (!res.ok) throw new ApiError(res.status, res.statusText)
  return res.arrayBuffer()
}

export function downloadUrl(url: string): void {
  const a = document.createElement("a")
  a.href = url
  a.rel = "noopener"
  a.click()
}

export function downloadFile(path: string): void {
  downloadUrl(fileContentUrl(path))
}

export interface FileUpload {
  done: Promise<void>
  abort: () => void
}

export function uploadFile(
  path: string,
  file: Blob,
  overwrite: boolean,
  onProgress: (fraction: number) => void,
): FileUpload {
  const xhr = new XMLHttpRequest()
  const done = new Promise<void>((resolve, reject) => {
    xhr.open("PUT", fileContentUrl(path, { overwrite }))
    xhr.setRequestHeader("X-Popcan", "1")
    xhr.setRequestHeader("Content-Type", "application/octet-stream")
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
