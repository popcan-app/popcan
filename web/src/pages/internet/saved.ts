export const MAX_QUEUED = 50

export interface Change<T> {
  apply: (current: T) => T
  send: (next: T) => Promise<T>
}

export interface Snapshot<T> {
  value: T | undefined
  saving: boolean
}

export interface Saved<T> {
  get: () => Snapshot<T>
  subscribe: (listener: () => void) => () => void
  load: () => Promise<T>
  save: (change: Change<T>) => Promise<T>
}

interface Entry<T> {
  change: Change<T>
  resolve: (value: T) => void
  reject: (error: unknown) => void
}

export function createSaved<T>(fetcher: () => Promise<T>): Saved<T> {
  let confirmed: { value: T } | undefined
  let queue: Entry<T>[] = []
  let running = false
  let recovering = false
  let reads = 0
  let accepted = 0
  let writes = 0
  let shown: Snapshot<T> = { value: undefined, saving: false }
  const listeners = new Set<() => void>()

  const emit = () => {
    shown = {
      value: confirmed && queue.reduce((v, e) => e.change.apply(v), confirmed.value),
      saving: queue.length > 0 || recovering,
    }
    for (const l of listeners) l()
  }

  const load = async () => {
    const read = ++reads
    const write = writes
    const value = await fetcher()
    if (write === writes && read > accepted) {
      accepted = read
      confirmed = { value }
      emit()
    }
    return value
  }

  const run = async () => {
    running = true
    for (let e = queue[0]; e && confirmed; e = queue[0]) {
      try {
        const value = await e.change.send(e.change.apply(confirmed.value))
        writes++
        confirmed = { value }
        queue = queue.slice(1)
        emit()
        e.resolve(value)
      } catch (error) {
        writes++
        queue = queue.slice(1)
        recovering = true
        emit()
        await load().catch(() => undefined)
        recovering = false
        emit()
        e.reject(error)
      }
    }
    running = false
  }

  return {
    get: () => shown,
    subscribe: (listener) => {
      listeners.add(listener)
      return () => listeners.delete(listener)
    },
    load,
    save: (change) =>
      new Promise((resolve, reject) => {
        if (!confirmed || queue.length >= MAX_QUEUED) {
          reject(new Error(""))
          return
        }
        queue = [...queue, { change, resolve, reject }]
        emit()
        if (!running) void run()
      }),
  }
}
