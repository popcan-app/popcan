import type { AddressAddressNow, AddressResult } from "../../api/api.gen"

export type AddressKind = "panel" | "pages"

function address(value: string): URL | undefined {
  if (!/^https?:\/\//i.test(value) || /[?#\s@]/.test(value)) return undefined
  try {
    const u = new URL(value)
    return u.pathname === "/" ? u : undefined
  } catch {
    return undefined
  }
}

export const isIP = (host: string): boolean => host.startsWith("[") || /^[\d.]+$/.test(host)

/** Whether an address leads every browser to the computer it runs on (RFC 6761). */
export const onThisComputer = (value: string): boolean => /[^.]\.localhost$/i.test(nameOf(value) ?? "")

export function pagesAddressOk(value: string, panel: string, here: string): boolean {
  if (!value) return true
  const u = address(value)
  if (!u || isIP(u.hostname) || (u.protocol !== "https:" && !onThisComputer(value))) return false
  return u.hostname !== address(panel)?.hostname && u.hostname !== here
}

export function proxyOk(value: string): boolean {
  if (!value) return true
  if (value.includes(":")) return /^[\da-f:.]+$/i.test(value) && URL.canParse(`http://[${value}]/`)
  const parts = value.split(".")
  return parts.length === 4 && parts.every((p) => /^(0|[1-9]\d{0,2})$/.test(p) && Number(p) < 256)
}

export const hostOf = (value: string): string => value.replace(/^https?:\/\//i, "").replace(/\/$/, "")

export const nameOf = (value: string): string | undefined => address(value)?.hostname

/** Whether this browser came by the address. */
export const isHere = (value: string | undefined, here: string): boolean =>
  value !== undefined && nameOf(value) !== undefined && nameOf(value) === nameOf(here)

export type FormProblem = "empty" | "wrong" | "same" | "here"

export function panelProblem(value: string): FormProblem | undefined {
  if (!value) return "empty"
  return address(value) ? undefined : "wrong"
}

export function pagesProblem(value: string, panel: string, here: string): FormProblem | undefined {
  if (!value || pagesAddressOk(value, panel, here)) return undefined
  const name = nameOf(value)
  if (name !== undefined && name === nameOf(panel)) return "same"
  return name !== undefined && name === here ? "here" : "wrong"
}

export type ProblemId = Exclude<AddressResult["problems"][number], "otherPort"> | "panelPort" | "pagesPort"

export interface Found {
  kind: AddressKind
  problem: ProblemId
  host?: string
  proxy?: string
}

/** What the last checks found, the most important first and those of the panel before those of the pages. */
export function foundOf(now: Pick<AddressAddressNow, "panel" | "pages">): Found[] {
  return (["panel", "pages"] as const).flatMap((kind) => {
    const { check } = now[kind]
    return (check?.problems ?? []).map((p) => ({
      kind,
      problem: p === "otherPort" ? (kind === "pages" ? ("pagesPort" as const) : ("panelPort" as const)) : p,
      host: check?.host,
      proxy: check?.proxy,
    }))
  })
}

const SOFT = new Set<ProblemId>(["proxyUnset", "proxySilent"])
export const isSoft = (f: Found): boolean => SOFT.has(f.problem)

/** When every saved address was checked last, or undefined when one of them was not. */
export function checkedAt(now: Pick<AddressAddressNow, "panel" | "pages">): number | undefined {
  const sides = [now.panel, now.pages].filter((x) => x.address)
  const times = sides.flatMap((x) => (x.check ? [x.check.at] : []))
  return times.length > 0 && times.length === sides.length ? Math.min(...times) : undefined
}

const HOME_IP = /^(10\.|127\.|169\.254\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|100\.(6[4-9]|[7-9]\d|1[01]\d|12[0-7])\.)/

export interface Place {
  /** self: only the server itself. home: a private network. open: anything else, or not known. */
  kind: "self" | "home" | "open"
  url?: string
  port: number
}

/** Where Popcan opens without an address from outside. */
export function placeOf(now: Pick<AddressAddressNow, "listens" | "own" | "port">): Place {
  const port = now.port ?? 8080
  if (now.listens === "server") return { kind: "self", url: now.own ?? `http://localhost:${port}`, port }
  if (!now.own) return { kind: "open", port }
  const name = nameOf(now.own) ?? ""
  const home =
    HOME_IP.test(name) || /^\[(f[cd]|fe80)/i.test(name) || (!isIP(name) && (!name.includes(".") || LOCAL.test(name)))
  return { kind: home ? "home" : "open", url: now.own, port }
}

export type ClaudeProblem = "none" | "http" | "port" | "local"

const LOCAL = /(^|\.)(localhost|local|internal|home\.arpa|lan|home)$/

/** Claude's servers call Popcan from the internet, over https on port 443 alone. */
export function claudeAddress(value: string): { url: string } | { problem: ClaudeProblem } {
  const u = address(value)
  if (!u) return { problem: "none" }
  if (isIP(u.hostname) || !u.hostname.includes(".") || LOCAL.test(u.hostname)) return { problem: "local" }
  if (u.protocol !== "https:") return { problem: "http" }
  if (u.port) return { problem: "port" }
  return { url: `${u.origin}/mcp` }
}

export type CheckSocket = Pick<WebSocket, "send" | "close" | "addEventListener">

/** Says hello at the address and ends when the answer comes, the connection closes or the time is up. */
export function sayHello(open: () => CheckSocket, wait: number): Promise<void> {
  return new Promise((resolve) => {
    let socket: CheckSocket | undefined
    const end = () => {
      clearTimeout(timer)
      socket?.close()
      resolve()
    }
    const timer = setTimeout(end, wait)
    try {
      socket = open()
    } catch {
      end()
      return
    }
    socket.addEventListener("open", () => socket?.send("popcan"))
    socket.addEventListener("message", end)
    socket.addEventListener("close", end)
  })
}
