import { ApiError } from "./request"

/** A file of a pack as text, or undefined when that side has none. */
export async function packText(
  source: string,
  pack: string,
  path: string,
  of: "new" | "mine" | "base" = "new",
): Promise<string | undefined> {
  const query = new URLSearchParams({ path, of })
  const res = await fetch(`/api/v1/packs/${encodeURIComponent(source)}/${encodeURIComponent(pack)}/file?${query}`, {
    headers: { "X-Popcan": "1" },
    credentials: "same-origin",
  })
  if (res.status === 404) return undefined
  if (!res.ok) throw new ApiError(res.status, res.statusText)
  return res.text()
}

export const packIcon = (source: string, pack: string) =>
  `/api/v1/packs/${encodeURIComponent(source)}/${encodeURIComponent(pack)}/icon`

export const shareZip = (id: string) => `/api/v1/packs/share/${encodeURIComponent(id)}/zip`
