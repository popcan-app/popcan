import {
  bucketFilesList,
  bucketUploadFinish,
  bucketUploadGet,
  bucketUploadStart,
  bucketUploadStop,
  type BucketUpload,
} from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { ApiError } from "../../api/request"
import { errorText } from "../../lib/act"
import { held } from "../../lib/held"
import { refusal } from "./model"
import { putFile, putPart } from "./raw"

/** The most one request brings. What is larger goes in parts. */
const ONE = 16 << 20
const TRIES = 5

export const timing = { wait: 2_000 }

export interface Upload {
  id: number
  bucket: string
  /** Its whole name in the bucket */
  name: string
  file: Blob
  over: boolean
  state: "waits" | "goes" | "cut" | "exists" | "failed"
  done: number
  why?: string
}

interface Store {
  all: readonly Upload[]
  /** How many files arrived in each bucket, so that its list is read again */
  arrived: Readonly<Record<string, number>>
}

export const isActive = (u: Upload) => u.state === "waits" || u.state === "goes" || u.state === "cut"

/** Uploads go on while the owner looks at other pages of the panel. */
export const uploads = held<Store>({ all: [], arrived: {} }, (s) => s.all.some(isActive))

const halts = new Map<number, AbortController>()
let last = 0
let pumping = false

const patch = (id: number, to: Partial<Upload>) =>
  uploads.change((s) => ({ ...s, all: s.all.map((u) => (u.id === id ? { ...u, ...to } : u)) }))
const drop = (id: number) => uploads.change((s) => ({ ...s, all: s.all.filter((u) => u.id !== id) }))

const pause = (signal: AbortSignal) =>
  new Promise<void>((resolve) => {
    const timer = setTimeout(resolve, timing.wait)
    signal.addEventListener("abort", () => {
      clearTimeout(timer)
      resolve()
    })
  })

const isCut = (e: unknown) =>
  e instanceof ApiError ? [502, 503, 504].includes(e.status) && codeOf(e) !== "storage" : e instanceof TypeError
const isLate = (e: unknown) => e instanceof ApiError && e.status === 408
const isLost = (e: unknown) => e instanceof ApiError && e.status === 404

interface Job {
  u: Upload
  signal: AbortSignal
  onDone: (done: number) => void
  onCut: () => void
}

/** Asks again until the line is back. Any other refusal is thrown. */
async function whole<T>({ signal, onCut }: Job, run: () => Promise<T>): Promise<T> {
  for (;;) {
    try {
      return await run()
    } catch (e) {
      if (signal.aborted || !isCut(e)) throw e
      onCut()
      await pause(signal)
      signal.throwIfAborted()
    }
  }
}

const isThere = async (job: Job): Promise<boolean> => {
  const { bucket, name, file } = job.u
  const folder = name.slice(0, name.lastIndexOf("/") + 1)
  const list = await whole(job, () => bucketFilesList({ bucket, folder, begins: name.slice(folder.length), most: 1 }))
  return list.files.some((f) => f.name === name && f.size === file.size)
}

async function sendWhole(job: Job): Promise<void> {
  const { u, signal, onCut } = job
  let cut = false
  const mine = { ...job, onCut: () => ((cut = true), onCut()) }
  try {
    await whole(mine, () => putFile(u.bucket, u.name, u.file, u.over, signal))
  } catch (e) {
    if (!cut || codeOf(e) !== "exists" || !(await isThere(job))) throw e
  }
}

async function sendParts(job: Job): Promise<void> {
  const { u, signal, onDone, onCut } = job
  const { bucket, name, file, over } = u
  const begin = () =>
    whole(job, () =>
      bucketUploadStart(
        { bucket },
        { name, size: file.size, ...(file.type && { type: file.type }), ...(over && { over }) },
      ),
    )
  let at: BucketUpload = { ...(await begin()) }
  let tries = 0
  let finishing = false
  let unsure = false
  try {
    for (;;) {
      signal.throwIfAborted()
      onDone(at.done)
      const sent = at.done >= file.size
      try {
        if (sent) {
          finishing = true
          await bucketUploadFinish({ bucket, id: at.id })
          return
        }
        const { done } = await putPart(bucket, at.id, at.done, file.slice(at.done, at.done + at.part), signal)
        if (done > at.done) tries = 0
        at.done = done
      } catch (e) {
        if (unsure && !signal.aborted && codeOf(e) === "exists" && (await isThere(job))) {
          void bucketUploadStop({ bucket, id: at.id }).catch(() => undefined)
          return
        }
        if (signal.aborted || !(isCut(e) || isLost(e) || isLate(e) || codeOf(e) === "changed")) throw e
        if (!isCut(e) && ++tries > TRIES) throw e
        if (isCut(e)) {
          onCut()
          unsure ||= sent
        }
        await pause(signal)
        signal.throwIfAborted()
        const id = at.id
        const now = await whole(job, () =>
          bucketUploadGet({ bucket, id }).catch((lost: unknown) => {
            if (isLost(lost)) return undefined
            throw lost
          }),
        )
        if (!now && finishing && (await isThere(job))) return
        at = now ?? (await begin())
      }
    }
  } catch (e) {
    void bucketUploadStop({ bucket, id: at.id }).catch(() => undefined)
    throw e
  }
}

async function send(u: Upload): Promise<void> {
  const halt = new AbortController()
  halts.set(u.id, halt)
  patch(u.id, { state: "goes", done: 0, why: undefined })
  const job: Job = {
    u,
    signal: halt.signal,
    onDone: (done) => patch(u.id, { state: "goes", done }),
    onCut: () => patch(u.id, { state: "cut" }),
  }
  try {
    await (u.file.size > ONE ? sendParts(job) : sendWhole(job))
    drop(u.id)
    uploads.change((s) => ({ ...s, arrived: { ...s.arrived, [u.bucket]: (s.arrived[u.bucket] ?? 0) + 1 } }))
  } catch (e) {
    if (halt.signal.aborted) drop(u.id)
    else if (codeOf(e) === "exists") patch(u.id, { state: "exists" })
    else patch(u.id, { state: "failed", why: refusal(e) ?? errorText(e) })
  } finally {
    halts.delete(u.id)
  }
}

async function pump(): Promise<void> {
  if (pumping) return
  pumping = true
  try {
    for (;;) {
      const next = uploads.get().all.find((u) => u.state === "waits")
      if (!next) return
      await send(next)
    }
  } finally {
    pumping = false
  }
}

export function addUploads(bucket: string, folder: string, files: readonly File[]): void {
  const more = files.map((file): Upload => ({
    id: ++last,
    bucket,
    name: `${folder}${file.name}`,
    file,
    over: false,
    state: "waits",
    done: 0,
  }))
  uploads.change((s) => ({ ...s, all: [...s.all, ...more] }))
  void pump()
}

export function replaceUpload(id: number): void {
  patch(id, { state: "waits", over: true })
  void pump()
}

export function dropUpload(id: number): void {
  const halt = halts.get(id)
  if (halt) halt.abort()
  else drop(id)
}
