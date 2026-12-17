import { isRecord } from "./card-props"

// The view side of MCP Apps, specification 2026-01-26 (modelcontextprotocol/ext-apps): JSON-RPC over postMessage.
export const PROTOCOL = "2026-01-26"
const ANSWER_TIMEOUT = 120_000
// A host may first ask the owner to allow the call.
const CALL_TIMEOUT = 30 * 60_000
const MAX_TEXT = 2000

export interface ToolResult {
  text: string
  failed: boolean
  data: unknown
  meta: Readonly<Record<string, unknown>>
}

export interface BridgeEvents {
  theme?: (scheme: "light" | "dark") => void
  result?: (result: ToolResult) => void
  cancelled?: () => void
}

export interface HostInfo {
  canCall: boolean
  canNote: boolean
  canOpen: boolean
}

export interface MessageLike {
  source: unknown
  origin: string
  data: unknown
}

export interface Port {
  /** The only window whose messages count. */
  host: unknown
  send: (message: object, origin: string) => void
  listen: (handler: (event: MessageLike) => void) => () => void
}

export interface Bridge {
  connect: () => Promise<HostInfo>
  call: (tool: string, args: Record<string, unknown>) => Promise<ToolResult>
  note: (text: string) => void
  open: (url: string) => void
  resized: (width: number, height: number) => void
  close: () => void
}

export function toolResult(raw: unknown): ToolResult {
  const r = isRecord(raw) ? raw : {}
  const { _meta: beside } = r
  const meta = isRecord(beside) ? beside : {}
  const parts: string[] = []
  for (const c of Array.isArray(r.content) ? (r.content as unknown[]) : []) {
    if (isRecord(c) && c.type === "text" && typeof c.text === "string") parts.push(c.text)
  }
  return {
    text: parts.join("\n"),
    failed: r.isError === true,
    // A card with much to show gets it here, and the model a shorter one.
    data: meta["app.popcan/card"] ?? r.structuredContent,
    meta,
  }
}

interface Waiting {
  resolve: (value: unknown) => void
  reject: (err: Error) => void
  timer: ReturnType<typeof setTimeout>
}

export function createBridge(port: Port, name: string, events: BridgeEvents): Bridge {
  const waiting = new Map<number, Waiting>()
  let next = 1
  let origin: string | undefined
  let ready = false
  let size = ""

  // postMessage cannot name an opaque origin, and may never match one with a scheme of the host app's own.
  const send = (message: object) =>
    port.send({ jsonrpc: "2.0", ...message }, origin && /^https?:/.test(origin) ? origin : "*")

  const request = (method: string, params: object, timeout = ANSWER_TIMEOUT) =>
    new Promise<unknown>((resolve, reject) => {
      const id = next
      next += 1
      const timer = setTimeout(() => {
        waiting.delete(id)
        reject(new Error("the host did not answer"))
      }, timeout)
      waiting.set(id, { resolve, reject, timer })
      send({ id, method, params })
    })

  const context = (raw: unknown) => {
    if (isRecord(raw) && (raw.theme === "light" || raw.theme === "dark")) events.theme?.(raw.theme)
  }

  const answer = (id: unknown, method: string) => {
    if (method === "ping" || method === "ui/resource-teardown") send({ id, result: {} })
    else send({ id, error: { code: -32601, message: "Method not found" } })
  }

  const onNotification = (method: string, params: unknown) => {
    switch (method) {
      case "ui/notifications/tool-result":
        events.result?.(toolResult(params))
        break
      case "ui/notifications/tool-cancelled":
        events.cancelled?.()
        break
      case "ui/notifications/host-context-changed":
        context(params)
        break
      default:
    }
  }

  const stop = port.listen((event) => {
    if (event.source !== port.host || (origin !== undefined && event.origin !== origin)) return
    const m = event.data
    if (!isRecord(m) || m.jsonrpc !== "2.0") return
    if (typeof m.method === "string") {
      if (!ready) return
      if (typeof m.id === "string" || typeof m.id === "number") answer(m.id, m.method)
      else onNotification(m.method, m.params)
      return
    }
    const w = typeof m.id === "number" ? waiting.get(m.id) : undefined
    if (!w) return
    waiting.delete(m.id as number)
    clearTimeout(w.timer)
    origin ??= event.origin
    if (isRecord(m.error)) {
      const text = typeof m.error.message === "string" ? m.error.message : "the host refused"
      w.reject(new Error(text.slice(0, MAX_TEXT)))
    } else w.resolve(m.result)
  })

  return {
    connect: async () => {
      const raw = await request("ui/initialize", {
        protocolVersion: PROTOCOL,
        appInfo: { name, version: "1" },
        appCapabilities: { availableDisplayModes: ["inline"] },
      })
      const result = isRecord(raw) ? raw : {}
      const caps = isRecord(result.hostCapabilities) ? result.hostCapabilities : {}
      context(result.hostContext)
      ready = true
      send({ method: "ui/notifications/initialized", params: {} })
      return {
        canCall: isRecord(caps.serverTools),
        canNote: isRecord(caps.updateModelContext) && isRecord(caps.updateModelContext.text),
        canOpen: isRecord(caps.openLinks),
      }
    },
    call: async (tool, args) => toolResult(await request("tools/call", { name: tool, arguments: args }, CALL_TIMEOUT)),
    note: (text) => {
      request("ui/update-model-context", { content: [{ type: "text", text }] }).catch(() => undefined)
    },
    open: (url) => {
      request("ui/open-link", { url }).catch(() => undefined)
    },
    resized: (width, height) => {
      const key = `${width}x${height}`
      if (!ready || key === size) return
      size = key
      send({ method: "ui/notifications/size-changed", params: { width, height } })
    },
    close: () => {
      stop()
      for (const w of waiting.values()) {
        clearTimeout(w.timer)
        w.reject(new Error("closed"))
      }
      waiting.clear()
    },
  }
}

export function windowPort(self: Window): Port {
  return {
    host: self.parent,
    send: (message, origin) => self.parent.postMessage(message, origin),
    listen: (handler) => {
      self.addEventListener("message", handler)
      return () => self.removeEventListener("message", handler)
    },
  }
}
