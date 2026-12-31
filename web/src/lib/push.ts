import { inboxGet, pushDeviceAdd, pushDeviceRenew, pushKey, type PushDevice } from "../api/api.gen"
import { ApiError } from "../api/request"
import { OPEN_MESSAGE, ownPage, wire } from "../push/worker"

export const PUSH_WORKER = "/push-worker.js"
/** Of the panel's own server. Another sender with another key takes the same file under a scope of its own. */
export const PUSH_SCOPE = "/push/"

export type Blocked = "insecure" | "homeScreen" | "unsupported" | "denied"

type Place = Window & typeof globalThis

const applePhone = (n: Navigator) =>
  /iPhone|iPad|iPod/.test(n.userAgent) || (n.userAgent.includes("Macintosh") && n.maxTouchPoints > 1)

const onHomeScreen = (w: Place) =>
  (w.navigator as Navigator & { standalone?: boolean }).standalone === true ||
  w.matchMedia("(display-mode: standalone)").matches

/** Why this browser cannot get push notifications, or nothing when it can. */
export function blockedBy(w: Place = window): Blocked | undefined {
  if (!w.isSecureContext) return "insecure"
  if (!("serviceWorker" in w.navigator) || !("PushManager" in w) || !("Notification" in w))
    return applePhone(w.navigator) && !onHomeScreen(w) ? "homeScreen" : "unsupported"
  return w.Notification.permission === "denied" ? "denied" : undefined
}

async function registered(): Promise<ServiceWorkerRegistration | undefined> {
  if (!("serviceWorker" in navigator)) return undefined
  const r = await navigator.serviceWorker.getRegistration(PUSH_SCOPE)
  return r && new URL(r.scope).pathname === PUSH_SCOPE ? r : undefined
}

async function subscription(): Promise<PushSubscription | undefined> {
  return (await (await registered())?.pushManager.getSubscription()) ?? undefined
}

function active(r: ServiceWorkerRegistration): Promise<void> {
  const worker = r.installing ?? r.waiting
  if (r.active || !worker) return Promise.resolve()
  return new Promise((resolve, reject) => {
    const look = () => {
      if (worker.state === "activated") resolve()
      else if (worker.state === "redundant") reject(new TypeError("the push worker did not start"))
    }
    worker.addEventListener("statechange", look)
    look()
  })
}

export function keyBytes(key: string): Uint8Array<ArrayBuffer> {
  return Uint8Array.from(atob(key.replaceAll("-", "+").replaceAll("_", "/")), (c) => c.charCodeAt(0))
}

const sameKey = (a: ArrayBuffer | null, b: Uint8Array) =>
  a !== null && a.byteLength === b.length && new Uint8Array(a).every((v, i) => v === b[i])

/** Turns notices on in this browser. Only a press of the owner may call it: the browser asks them for the right first. */
export async function turnOn(words: boolean): Promise<PushDevice | Blocked> {
  if ((await Notification.requestPermission()) !== "granted") return "denied"
  const key = keyBytes((await pushKey()).key)
  const r = await navigator.serviceWorker.register(PUSH_WORKER, { scope: PUSH_SCOPE })
  await active(r)
  let sub = await r.pushManager.getSubscription()
  if (sub && !sameKey(sub.options.applicationServerKey, key)) {
    await sub.unsubscribe()
    sub = null
  }
  sub ??= await r.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: key })
  try {
    return await pushDeviceAdd({ ...wire(sub), words })
  } catch (e) {
    await sub.unsubscribe()
    throw e
  }
}

/** Ends the subscription in this browser. */
export async function turnOff(): Promise<void> {
  await (await subscription())?.unsubscribe()
}

/** Tells the server that this browser is still there. One that was ended elsewhere ends here too. */
export async function renew(): Promise<PushDevice | undefined> {
  const sub = await subscription()
  if (!sub) return undefined
  try {
    return await pushDeviceRenew(wire(sub))
  } catch (e) {
    if (!(e instanceof ApiError) || e.status !== 404) throw e
    await sub.unsubscribe()
    return undefined
  }
}

/** Whether nothing is left to do for the entry of the Inbox at a page. */
async function settled(path: unknown): Promise<boolean> {
  const id = typeof path === "string" ? /^\/inbox\/(\w+)$/.exec(path)?.[1] : undefined
  if (!id) return false
  try {
    const it = await inboxGet({ id })
    return it.status !== "pending" && (it.status !== "open" || !it.unread || it.stale === true)
  } catch (e) {
    return e instanceof ApiError && e.status === 404
  }
}

/** Takes away the notices of what is settled and of the page that is open now. */
export async function tidy(location: string): Promise<void> {
  const notices = (await (await registered())?.getNotifications()) ?? []
  await Promise.all(
    notices.map(async (n) => {
      const data = n.data as { path?: unknown; quiet?: unknown } | null
      if (data?.quiet === true || data?.path === location || (await settled(data?.path))) n.close()
    }),
  )
}

/** Hears which page a pressed notice opens, and tells the worker that this window opens it. */
export function onPressed(open: (path: string) => void): () => void {
  if (!("serviceWorker" in navigator)) return () => {}
  const heard = (e: MessageEvent) => {
    const data = e.data as { kind?: unknown; path?: unknown } | null
    if (data?.kind !== OPEN_MESSAGE) return
    e.ports[0]?.postMessage(true)
    open(ownPage(data.path))
  }
  navigator.serviceWorker.addEventListener("message", heard)
  navigator.serviceWorker.startMessages()
  return () => navigator.serviceWorker.removeEventListener("message", heard)
}
