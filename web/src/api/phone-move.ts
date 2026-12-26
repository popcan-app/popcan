import { ApiError } from "./request"

/** Gives an app the file it needs on a machine with another type of processor. */
export async function phoneMoveFile(machine: string, pkg: string, file: File): Promise<void> {
  const res = await fetch(`/api/v1/device/move/${encodeURIComponent(machine)}/apps/${encodeURIComponent(pkg)}`, {
    method: "PUT",
    headers: { "X-Popcan": "1", "Content-Type": "application/octet-stream" },
    credentials: "same-origin",
    body: file,
  })
  if (res.ok) return
  const problem: unknown = await res.json().catch(() => undefined)
  throw new ApiError(res.status, res.statusText, [], problem)
}
