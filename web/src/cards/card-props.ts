export interface CardToolResult {
  text: string
}

export interface CardProps {
  data: unknown
  images?: Readonly<Record<string, string>>
  /** Calls one of the tools the server lets this card call. Absent when the host cannot. */
  call?: (tool: string, args: Record<string, unknown>) => Promise<CardToolResult>
  /** Tells the model what the owner did, where the host takes it. */
  note?: (text: string) => void
}

export function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v)
}
