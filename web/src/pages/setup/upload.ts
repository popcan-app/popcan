import { setupRestoreGet, type BackupUpload } from "../../api/api.gen"
import { ApiError } from "../../api/request"

const PIECE = 8 * 1024 ** 2
const AGAIN_MS = 3_000

export interface UploadNews {
  got: number
  /** Seconds left, once that can be said */
  left?: number
  broken?: boolean
}

interface Upload {
  token: string
  file: Blob
  from: number
  signal: AbortSignal
  onNews: (news: UploadNews) => void
  piece?: number
  againMs?: number
}

const pause = (ms: number, signal: AbortSignal) =>
  new Promise<void>((resolve) => {
    const end = () => {
      clearTimeout(timer)
      resolve()
    }
    const timer = setTimeout(end, ms)
    signal.addEventListener("abort", end, { once: true })
  })

/** Nothing sent later can mend these: the link is dead, the file is another one, a proxy lets no piece through, or the disk is full. */
const FINAL: ReadonlySet<number> = new Set([403, 404, 413, 415, 422, 507])

async function send({ token, file, signal }: Upload, from: number, size: number): Promise<number> {
  const res = await fetch(`/api/v1/session/setup/restore/upload?from=${from}`, {
    method: "PUT",
    headers: { "X-Popcan": "1", "X-Popcan-Setup": token, "Content-Type": "application/octet-stream" },
    body: file.slice(from, from + size),
    credentials: "same-origin",
    signal,
  })
  if (!res.ok && res.status !== 409) throw new ApiError(res.status, res.statusText)
  return ((await res.json()) as BackupUpload).got
}

/** Sends a file piece by piece and goes on after a line that broke, for as long as the page is open. */
export async function upload(u: Upload): Promise<void> {
  const { file, signal, onNews, token, piece = PIECE, againMs = AGAIN_MS } = u
  let got = u.from
  let since = { at: Date.now(), got }
  while (got < file.size && !signal.aborted) {
    try {
      // oxlint-disable-next-line no-await-in-loop
      const next = await send(u, got, piece)
      if (next === got) throw new Error("nothing arrived")
      got = next
      const rate = (got - since.got) / Math.max(1, Date.now() - since.at)
      onNews({ got, left: rate > 0 ? (file.size - got) / rate / 1000 : undefined })
    } catch (e) {
      if (signal.aborted) return
      if (e instanceof ApiError && FINAL.has(e.status)) throw e
      onNews({ got, broken: true })
      // oxlint-disable-next-line no-await-in-loop
      await pause(againMs, signal)
      // oxlint-disable-next-line no-await-in-loop
      const now = signal.aborted ? undefined : await setupRestoreGet({ token }).catch(() => undefined)
      if (now && !now.upload) return
      got = now?.upload?.got ?? got
      since = { at: Date.now(), got }
    }
  }
}
