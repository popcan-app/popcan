export type Politeness = "polite" | "assertive"

export interface AnnouncerQueueOptions {
  interval?: number
  limit?: number
  schedule?: (run: () => void, ms: number) => unknown
  cancel?: (handle: unknown) => void
}

export interface AnnouncerQueue {
  push: (text: string) => void
  clear: () => void
  dispose: () => void
}

export const maxAnnouncementLength = 500

export function createAnnouncerQueue(
  show: (text: string) => void,
  {
    interval = 700,
    limit = 20,
    schedule = (run, ms) => setTimeout(run, ms),
    cancel = (handle) => clearTimeout(handle as ReturnType<typeof setTimeout>),
  }: AnnouncerQueueOptions = {},
): AnnouncerQueue {
  const pending: string[] = []
  let current: string | undefined
  let timer: unknown

  const next = () => {
    const text = pending.shift()
    current = text
    show(text ?? "")
    timer = text === undefined ? undefined : schedule(next, interval)
  }

  return {
    push: (raw) => {
      const text = raw.replace(/\s+/g, " ").trim().slice(0, maxAnnouncementLength)
      if (!text || text === current || pending.includes(text)) return
      pending.push(text)
      if (pending.length > limit) pending.shift()
      if (timer === undefined) next()
    },
    clear: () => {
      pending.length = 0
      if (timer !== undefined) cancel(timer)
      timer = undefined
      current = undefined
      show("")
    },
    dispose: () => {
      pending.length = 0
      if (timer !== undefined) cancel(timer)
      timer = undefined
    },
  }
}
