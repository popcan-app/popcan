export interface Note {
  tag: string
  title: string
  text: string
  path: string
  quiet: boolean
  icon: string
}

interface WindowClientLike {
  url: string
  focused: boolean
  visibilityState: string
  focus(): Promise<unknown>
  postMessage(message: unknown, transfer: Transferable[]): void
}

export interface PushWorkerScope {
  location: { origin: string }
  registration: {
    showNotification(title: string, options: NotificationOptions & { renotify?: boolean }): Promise<void>
    pushManager: Pick<PushManager, "subscribe">
  }
  clients: {
    matchAll(options: { type: "window"; includeUncontrolled: boolean }): Promise<readonly WindowClientLike[]>
    openWindow(url: string): Promise<unknown>
  }
  fetch: (input: string, init: RequestInit) => Promise<unknown>
  skipWaiting(): Promise<void>
  addEventListener(type: string, listener: (event: never) => void): void
}

interface Waits {
  waitUntil(work: Promise<unknown>): void
}

export const OPEN_MESSAGE = "popcan-open"
export const ANSWER_MS = 700

const FALLBACK: Note = {
  tag: "popcan",
  title: "Popcan",
  text: "Something new is in Popcan.",
  path: "/inbox",
  quiet: false,
  icon: "/icon-192.png",
}

const own = (path: unknown, other: string) =>
  typeof path === "string" && /^\/(?![/\\])[^\s\\]*$/.test(path) ? path : other

/** A page of the panel. Whatever else is written there opens the Inbox. */
export const ownPage = (path: unknown): string => own(path, FALLBACK.path)

const text = (v: unknown) => (typeof v === "string" ? v : "")

export function readNote(read: () => unknown): Note {
  try {
    const raw = read()
    if (typeof raw !== "object" || raw === null) return FALLBACK
    const n = raw as Partial<Record<keyof Note, unknown>>
    if (!text(n.title)) return FALLBACK
    return {
      tag: text(n.tag) || FALLBACK.tag,
      title: text(n.title),
      text: text(n.text),
      path: ownPage(n.path),
      quiet: n.quiet === true,
      icon: own(n.icon, FALLBACK.icon),
    }
  } catch {
    return FALLBACK
  }
}

function answers(client: WindowClientLike, path: string): Promise<boolean> {
  return new Promise((resolve) => {
    const { port1, port2 } = new MessageChannel()
    const done = (yes: boolean) => {
      clearTimeout(timer)
      port1.close()
      resolve(yes)
    }
    const timer = setTimeout(() => done(false), ANSWER_MS)
    port1.addEventListener("message", () => done(true))
    port1.start()
    client.postMessage({ kind: OPEN_MESSAGE, path }, [port2])
  })
}

const order = (c: WindowClientLike) => (c.focused ? 0 : c.visibilityState === "visible" ? 1 : 2)

export function install(w: PushWorkerScope): void {
  const open = async (path: string) => {
    const all = await w.clients.matchAll({ type: "window", includeUncontrolled: true })
    const nearest = all
      .filter((c) => new URL(c.url).origin === w.location.origin)
      .toSorted((a, b) => order(a) - order(b))[0]
    if (nearest && (await answers(nearest, path))) return nearest.focus()
    return w.clients.openWindow(path)
  }

  w.addEventListener("install", (e: Waits) => e.waitUntil(w.skipWaiting()))

  // A browser takes the right to push away from a site whose push shows nothing, so each one shows something.
  w.addEventListener("push", (e: Waits & { data: { json(): unknown } | null }) => {
    const n = readNote(() => e.data?.json())
    e.waitUntil(
      w.registration.showNotification(n.title, {
        body: n.text,
        tag: n.tag,
        renotify: !n.quiet,
        silent: n.quiet,
        icon: n.icon,
        badge: "/badge.png",
        data: { path: n.path, quiet: n.quiet },
      }),
    )
  })

  w.addEventListener("notificationclick", (e: Waits & { notification: Pick<Notification, "close" | "data"> }) => {
    e.notification.close()
    const data = e.notification.data as { path?: unknown } | null
    e.waitUntil(open(ownPage(data?.path)))
  })

  w.addEventListener(
    "pushsubscriptionchange",
    (e: Waits & { oldSubscription?: PushSubscription | null; newSubscription?: PushSubscription | null }) => {
      const renew = async () => {
        const was = e.oldSubscription
        if (!was) return
        const now =
          e.newSubscription ??
          (await w.registration.pushManager.subscribe({
            userVisibleOnly: true,
            applicationServerKey: was.options.applicationServerKey,
          }))
        await w.fetch("/api/v1/push/here", {
          method: "PUT",
          credentials: "same-origin",
          headers: { "Content-Type": "application/json", "X-Popcan": "1" },
          body: JSON.stringify({ ...wire(now), was: was.endpoint }),
        })
      }
      e.waitUntil(renew())
    },
  )
}

export interface Wire {
  endpoint: string
  key: string
  secret: string
}

export function wire(s: Pick<PushSubscription, "toJSON">): Wire {
  const { endpoint = "", keys = {} } = s.toJSON()
  return { endpoint, key: keys.p256dh ?? "", secret: keys.auth ?? "" }
}
