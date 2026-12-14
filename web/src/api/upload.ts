import { ApiError } from "./request"

export function uploadId(name: string, random: () => number): string {
  const base = name
    .toLowerCase()
    .replace(/\.[a-z0-9]+$/, "")
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 40)
  const suffix = Math.floor(random() * 36 ** 6)
    .toString(36)
    .padStart(6, "0")
  return `${base || "upload"}-${suffix}`
}

export function packageUploadUrl(id: string, name: string): string {
  return `/api/v1/device/packages/uploads/${encodeURIComponent(id)}?${new URLSearchParams({ name })}`
}

export async function uploadPackage(id: string, file: Blob, name: string): Promise<void> {
  const res = await fetch(packageUploadUrl(id, name), {
    method: "PUT",
    headers: { "X-Popcan": "1", "Content-Type": "application/octet-stream" },
    body: file,
    credentials: "same-origin",
  })
  if (!res.ok) throw new ApiError(res.status, res.statusText)
}
