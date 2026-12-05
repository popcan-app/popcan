export type EventTone = "primary" | "agent" | "ok" | "warn" | "danger" | "brand" | "muted"

export const toneBar: Record<EventTone, string> = {
  primary: "bg-primary",
  agent: "bg-agent",
  ok: "bg-ok",
  warn: "bg-warn",
  danger: "bg-danger",
  brand: "bg-brand",
  muted: "bg-muted-foreground",
}

export const toneEdge: Record<EventTone, string> = {
  primary: "before:bg-primary",
  agent: "before:bg-agent",
  ok: "before:bg-ok",
  warn: "before:bg-warn",
  danger: "before:bg-danger",
  brand: "before:bg-brand",
  muted: "before:bg-muted-foreground",
}

export const toneSoft: Record<EventTone, string> = {
  primary: "bg-primary/12",
  agent: "bg-agent/12",
  ok: "bg-ok/12",
  warn: "bg-warn/12",
  danger: "bg-danger/12",
  brand: "bg-brand/12",
  muted: "bg-muted-foreground/12",
}

export const toneFill: Record<EventTone, string> = {
  primary: "bg-primary/22",
  agent: "bg-agent/22",
  ok: "bg-ok/22",
  warn: "bg-warn/22",
  danger: "bg-danger/22",
  brand: "bg-brand/22",
  muted: "bg-muted-foreground/22",
}

export const toneApproach: Record<EventTone, string> = {
  primary: "bg-primary/10",
  agent: "bg-agent/10",
  ok: "bg-ok/10",
  warn: "bg-warn/10",
  danger: "bg-danger/10",
  brand: "bg-brand/10",
  muted: "bg-muted-foreground/10",
}
