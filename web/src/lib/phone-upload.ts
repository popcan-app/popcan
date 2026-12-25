import { type FileUpload, uploadFile } from "../api/files"
import { ApiError } from "../api/request"
import { t } from "../i18n"

const FOLDER = "/Download"
const NAMES = 20

type Send = (path: string, file: Blob, overwrite: boolean, onProgress: (fraction: number) => void) => FileUpload

function numbered(name: string, n: number): string {
  if (n === 0) return name
  const dot = name.lastIndexOf(".")
  return dot > 0 ? `${name.slice(0, dot)} (${n})${name.slice(dot)}` : `${name} (${n})`
}

/** Puts a file into the phone's Download folder, under the next free name when one is taken, and answers its path there. */
export async function putOnPhone(file: File, signal: AbortSignal, send: Send = uploadFile): Promise<string> {
  for (let n = 0; ; n++) {
    signal.throwIfAborted()
    const path = `${FOLDER}/${numbered(file.name, n)}`
    const job = send(path, file, false, () => undefined)
    const stop = () => job.abort()
    signal.addEventListener("abort", stop)
    try {
      await job.done
      return path
    } catch (e) {
      if (!(e instanceof ApiError && e.status === 409) || n + 1 >= NAMES) throw e
    } finally {
      signal.removeEventListener("abort", stop)
    }
  }
}

/** Why the phone did not take a file. */
export function uploadProblem(e: unknown): string {
  switch (e instanceof ApiError ? e.status : 0) {
    case 403:
      return t("files.error.rejected")
    case 409:
      return t("files.error.conflict")
    case 413:
      return t("files.error.tooLarge")
    case 503:
      return t("files.error.busy")
    case 507:
      return t("files.error.storage")
    default:
      return t("app.error")
  }
}
