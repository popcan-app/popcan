import type { AppFile } from "./api.gen"
import { ApiError } from "./request"

export interface AppUpload {
  done: Promise<AppFile>
  abort: () => void
}

export function appFileUrl(name: string, pkg?: string): string {
  const q = new URLSearchParams({ name: name.slice(0, 200) })
  if (pkg) q.set("package", pkg)
  return `/api/v1/apps/files?${q}`
}

/** Sends an app file to the phone, which reads it; nothing installs yet. */
export function uploadAppFile(file: File, pkg: string | undefined, onProgress: (share: number) => void): AppUpload {
  const xhr = new XMLHttpRequest()
  const done = new Promise<AppFile>((resolve, reject) => {
    xhr.open("POST", appFileUrl(file.name, pkg))
    xhr.setRequestHeader("X-Popcan", "1")
    xhr.setRequestHeader("Content-Type", "application/octet-stream")
    xhr.upload.addEventListener("progress", (e) => {
      if (e.lengthComputable && e.total > 0) onProgress(e.loaded / e.total)
    })
    xhr.addEventListener("load", () => {
      if (xhr.status >= 200 && xhr.status < 300) resolve(JSON.parse(xhr.responseText) as AppFile)
      else reject(new ApiError(xhr.status, xhr.statusText))
    })
    xhr.addEventListener("error", () => reject(new ApiError(0, "network error")))
    xhr.addEventListener("abort", () => reject(new ApiError(0, "aborted")))
    xhr.send(file)
  })
  return { done, abort: () => xhr.abort() }
}
