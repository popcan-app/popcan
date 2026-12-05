import type { FileInfo } from "../api/api.gen"
import { ApiError } from "../api/request"
import { exportUrl, parseUploaded, uploadUrl } from "./agentdata-model"

export interface DatabaseUpload {
  done: Promise<FileInfo>
  abort: () => void
}

export function uploadDatabase(file: File, onProgress: (fraction: number) => void): DatabaseUpload {
  const xhr = new XMLHttpRequest()
  const done = new Promise<FileInfo>((resolve, reject) => {
    xhr.open("PUT", uploadUrl(file.name))
    xhr.setRequestHeader("X-Popcan", "1")
    xhr.setRequestHeader("Content-Type", "application/octet-stream")
    xhr.upload.addEventListener("progress", (e) => {
      if (e.lengthComputable && e.total > 0) onProgress(e.loaded / e.total)
    })
    xhr.addEventListener("load", () => {
      const info = xhr.status >= 200 && xhr.status < 300 ? parseUploaded(xhr.responseText) : undefined
      if (info) resolve(info)
      else reject(new ApiError(xhr.status, xhr.statusText))
    })
    xhr.addEventListener("error", () => reject(new ApiError(0, "network error")))
    xhr.addEventListener("abort", () => reject(new ApiError(0, "aborted")))
    xhr.send(file)
  })
  return { done, abort: () => xhr.abort() }
}

export function downloadDatabase(kind: string, id: string, file: string): void {
  const a = document.createElement("a")
  a.href = exportUrl(kind, id, file)
  a.rel = "noopener"
  a.click()
}
