import type { AddressResult } from "../api/api.gen"
import type { MessageKey } from "../i18n"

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

export function panelAddressOk(value: string, pages: string): boolean {
  if (!value) return true
  const u = address(value)
  return u !== undefined && u.hostname !== address(pages)?.hostname
}

export function pagesAddressOk(value: string, panel: string, here: string): boolean {
  if (!value) return true
  const u = address(value)
  if (!u || u.protocol !== "https:" || isIP(u.hostname)) return false
  return u.hostname !== address(panel)?.hostname && u.hostname !== here
}

export function proxyOk(value: string): boolean {
  if (!value) return true
  if (value.includes(":")) return /^[\da-f:.]+$/i.test(value) && URL.canParse(`http://[${value}]/`)
  const parts = value.split(".")
  return parts.length === 4 && parts.every((p) => /^(0|[1-9]\d{0,2})$/.test(p) && Number(p) < 256)
}

type Problem = AddressResult["problems"][number]

export function problemKey(problem: Problem, kind: AddressKind): MessageKey {
  if (problem !== "otherPort") return `settings.network.check.problem.${problem}`
  return kind === "pages" ? "settings.network.check.problem.pagesPort" : "settings.network.check.problem.panelPort"
}

export type ClaudeProblem = "none" | "http" | "port" | "local"

const LOCAL = /(^|\.)(localhost|local|internal|home\.arpa|lan|home)$/

/** Claude's servers call Popcan from the internet, over https on port 443 alone. */
export function claudeAddress(origin: string, ddns: string | undefined): { url: string } | { problem: ClaudeProblem } {
  const own = reachable(origin || ddns || "")
  return "problem" in own && ddns ? reachable(ddns) : own
}

function reachable(value: string): { url: string } | { problem: ClaudeProblem } {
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
