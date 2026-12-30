import {
  serverAppsDataUpload,
  serverAppsDataUploadFinish,
  serverAppsDataUploadGet,
  serverAppsDataUploadStop,
  type ServerAppData,
} from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { ApiError } from "../../api/request"
import { sendDataPart } from "../../api/server-files"

const TRIES = 5
const WAIT_MS = 2_000

export interface Sending {
  done: Promise<ServerAppData>
  stop: () => void
}

const wait = (ms: number, signal: AbortSignal) =>
  new Promise<void>((resolve) => {
    const timer = setTimeout(resolve, ms)
    signal.addEventListener("abort", () => {
      clearTimeout(timer)
      resolve()
    })
  })

/** A break of the line, or a part that is there already, is no reason to begin again. */
const goesOn = (e: unknown) =>
  e instanceof ApiError ? [502, 503, 504].includes(e.status) || codeOf(e) === "changed" : e instanceof TypeError

/** Sends a file of any size into the folder of an app, part by part, and goes on from what is there after a break. */
export function sendData(
  app: string,
  { path, file, over }: { path: string; file: Blob; over: boolean },
  onShare: (share: number) => void,
  waitMs = WAIT_MS,
): Sending {
  const halt = new AbortController()
  const { signal } = halt
  const run = async (): Promise<ServerAppData> => {
    let { id, done, part } = await serverAppsDataUpload({ app }, { path, size: file.size, ...(over && { over }) })
    try {
      let tries = 0
      while (done < file.size) {
        signal.throwIfAborted()
        try {
          const before = done
          done = (await sendDataPart(app, id, done, file.slice(done, done + part), signal)).done
          if (done > before) tries = 0
          else if (++tries > TRIES) throw new Error("no progress")
        } catch (e) {
          if (signal.aborted || !goesOn(e) || ++tries > TRIES) throw e
          await wait(waitMs, signal)
          signal.throwIfAborted()
          const now = await serverAppsDataUploadGet({ app, id }).catch(() => undefined)
          if (now) ({ done, part } = now)
        }
        onShare(file.size > 0 ? done / file.size : 1)
      }
      return await serverAppsDataUploadFinish({ app, id })
    } catch (e) {
      void serverAppsDataUploadStop({ app, id }).catch(() => undefined)
      throw e
    }
  }
  return { done: run(), stop: () => halt.abort() }
}
