import { useSyncExternalStore } from "react"

type Listener = () => void
const listeners = new Set<Listener>()

function emit() {
  for (const l of listeners) l()
}

if (typeof window !== "undefined") window.addEventListener("popstate", emit)

function subscribe(l: Listener) {
  listeners.add(l)
  return () => listeners.delete(l)
}

function snapshot(): string {
  return typeof window === "undefined" ? "/" : window.location.pathname + window.location.search
}

export function navigate(to: string, replace = false) {
  if (to === snapshot()) return
  if (replace) window.history.replaceState(null, "", to)
  else window.history.pushState(null, "", to)
  emit()
}

export function useLocation(): string {
  return useSyncExternalStore(subscribe, snapshot, () => "/")
}

export interface Match {
  params: Record<string, string>
  query: URLSearchParams
}

function decoded(part: string): string | undefined {
  try {
    return decodeURIComponent(part)
  } catch {
    return undefined
  }
}

export function match(pattern: string, location: string): Match | null {
  const [path = "/", search = ""] = location.split("?")
  const pp = pattern.split("/").filter(Boolean)
  const lp = path.split("/").filter(Boolean)
  const rest = pp.at(-1) === "*"
  if (rest ? lp.length < pp.length - 1 : lp.length !== pp.length) return null
  const params: Record<string, string> = {}
  for (let i = 0; i < pp.length; i++) {
    const p = pp[i] ?? ""
    if (p === "*") {
      const parts = lp.slice(i).map(decoded)
      if (parts.includes(undefined)) return null
      params["*"] = parts.join("/")
      break
    }
    const l = lp[i]
    if (l === undefined) return null
    if (p.startsWith(":")) {
      const value = decoded(l)
      if (value === undefined) return null
      params[p.slice(1)] = value
    } else if (p !== l) return null
  }
  return { params, query: new URLSearchParams(search) }
}

export interface LinkClick {
  button: number
  metaKey: boolean
  ctrlKey: boolean
  shiftKey: boolean
  altKey: boolean
  defaultPrevented: boolean
}

/** The panel's path a plain click on a link opens in place; a jump within the page it is on stays the browser's. */
export function ownPath(e: LinkClick, href: string, target: string, origin: string, here = ""): string | undefined {
  if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return undefined
  if (target !== "" && target !== "_self") return undefined
  let url: URL
  try {
    url = new URL(href)
  } catch {
    return undefined
  }
  if (url.origin !== origin || url.pathname.startsWith("/api/")) return undefined
  const to = url.pathname + url.search
  if (url.hash !== "" && to === here) return undefined
  return to
}

/** Opens links of the panel without loading it again. */
export function followLink(e: LinkClick & { target: EventTarget; preventDefault: () => void }) {
  const a = e.target instanceof Element ? e.target.closest("a") : null
  if (!a || a.hasAttribute("download")) return
  const to = ownPath(e, a.href, a.target, window.location.origin, window.location.pathname + window.location.search)
  if (to === undefined) return
  e.preventDefault()
  navigate(to)
}
