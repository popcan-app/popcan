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

export async function uploadPackage(device: string, id: string, file: Blob, name: string): Promise<void> {
  const url = `/api/v1/devices/${encodeURIComponent(device)}/packages/uploads/${encodeURIComponent(id)}?${new URLSearchParams({ name })}`
  const res = await fetch(url, {
    method: "PUT",
    headers: { "X-Popcan": "1", "Content-Type": "application/octet-stream" },
    body: file,
    credentials: "same-origin",
  })
  if (!res.ok) throw new ApiError(res.status, res.statusText)
}
