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
      params["*"] = lp.slice(i).map(decodeURIComponent).join("/")
      break
    }
    const l = lp[i]
    if (l === undefined) return null
    if (p.startsWith(":")) params[p.slice(1)] = decodeURIComponent(l)
    else if (p !== l) return null
  }
  return { params, query: new URLSearchParams(search) }
}
