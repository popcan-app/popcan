export interface CardToolResult {
  text: string
  data?: unknown
  images?: Readonly<Record<string, string>>
}

export interface CardProps {
  data: unknown
  images?: Readonly<Record<string, string>>
  /** What the server sent beside the answer, for the card alone. */
  meta?: Readonly<Record<string, unknown>>
  /** Calls one of the tools the server lets this card call. Absent when the host cannot. */
  call?: (tool: string, args: Record<string, unknown>) => Promise<CardToolResult>
  /** Tells the model what the owner did, where the host takes it. */
  note?: (text: string) => void
  /** Drawn by the panel itself, where links stay in the panel. */
  panel?: boolean
  /** Opens a web address in the owner's browser, where the host does that for cards. */
  open?: (url: string) => void
}

export function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v)
}

export function clip(v: unknown, max: number): string {
  if (typeof v !== "string") return ""
  if (v.length <= max) return v
  return `${v.slice(0, max - 1).replace(/[\uD800-\uDBFF]$/, "")}…`
}

export function whole(v: unknown): number {
  return typeof v === "number" && Number.isFinite(v) && v > 0 ? Math.min(Math.trunc(v), 4e12) : 0
}

export function records(v: unknown, max: number): Record<string, unknown>[] {
  return Array.isArray(v) ? (v as unknown[]).slice(0, max).filter(isRecord) : []
}

export function texts(v: unknown, max: number, length: number): string[] {
  return Array.isArray(v)
    ? (v as unknown[])
        .slice(0, max)
        .map((x) => clip(x, length))
        .filter((x) => x !== "")
    : []
}

const PICTURE = /^data:image\/(?:png|jpeg|webp);base64,[A-Za-z0-9+/=]+$/

export function picture(v: unknown): string | undefined {
  return typeof v === "string" && PICTURE.test(v) ? v : undefined
}

const PANEL_PATH = /^\/(?:(?:wallet|inbox|skills|pages)(?:[/?]|$)|$)/

/** A page of the panel from a link of the server, whatever address it was made for. */
export function panelPath(link: string): string {
  try {
    const u = new URL(link, "http://panel")
    return PANEL_PATH.test(u.pathname) ? u.pathname + u.search : ""
  } catch {
    return ""
  }
}
