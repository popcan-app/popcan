import { ApiError } from "./request"

export function artifactUrl(slug: string, id: string): string {
  return `/api/v1/skills/${encodeURIComponent(slug)}/artifacts/${encodeURIComponent(id)}`
}

export async function readArtifact(slug: string, id: string): Promise<ArrayBuffer> {
  const res = await fetch(artifactUrl(slug, id), { headers: { "X-Popcan": "1" }, credentials: "same-origin" })
  if (!res.ok) throw new ApiError(res.status, res.statusText)
  return res.arrayBuffer()
}
