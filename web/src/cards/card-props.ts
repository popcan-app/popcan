export interface CardToolResult {
  text: string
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
  /** Opens a web address in the owner's browser, where the host does that for cards. */
  open?: (url: string) => void
}

export function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v)
}
