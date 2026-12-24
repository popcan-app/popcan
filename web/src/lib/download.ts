import { ApiError } from "../api/request"

export async function download(path: string, fallbackName: string): Promise<void> {
  const res = await fetch(path, { headers: { "X-Popcan": "1" }, credentials: "same-origin" })
  if (!res.ok) {
    let detail = res.statusText
    try {
      const j = (await res.json()) as { detail?: string }
      if (j.detail) detail = j.detail
    } catch {
      // the body was not JSON
    }
    throw new ApiError(res.status, detail)
  }
  const name = filenameOf(res.headers.get("Content-Disposition")) ?? fallbackName
  save(name, await res.blob())
}

export function saveText(name: string, text: string): void {
  save(name, new Blob([text], { type: "text/plain" }))
}

function save(name: string, blob: Blob): void {
  const url = URL.createObjectURL(blob)
  const a = document.createElement("a")
  a.href = url
  a.download = name
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 10_000)
}

export function filenameOf(disposition: string | null): string | undefined {
  const m = disposition ? /filename="([A-Za-z0-9._-]{1,200})"/.exec(disposition) : null
  return m?.[1]
}
