export type WidgetAccent = "primary" | "brand" | "agent" | "ok" | "warn" | "danger"

export type WidgetTone = "plain" | "tint" | "solid"

export const accentVars: Record<WidgetAccent, string> = {
  primary: "[--wa:var(--color-primary)] [--on-wa:var(--color-primary-foreground)]",
  brand: "[--wa:var(--color-brand)] [--on-wa:var(--color-brand-foreground)]",
  agent: "[--wa:var(--color-agent)] [--on-wa:var(--color-agent-foreground)]",
  ok: "[--wa:var(--color-ok)] [--on-wa:var(--color-foreground)]",
  warn: "[--wa:var(--color-warn)] [--on-wa:var(--color-foreground)]",
  danger: "[--wa:var(--color-danger)] [--on-wa:var(--color-danger-foreground)]",
}

const solidAccents = new Set<WidgetAccent>(["primary", "brand", "agent", "danger"])

export function shownTone(tone: WidgetTone, accent: WidgetAccent): WidgetTone {
  return tone === "solid" && !solidAccents.has(accent) ? "tint" : tone
}

export const toneClasses: Record<WidgetTone, string> = {
  plain:
    "bg-surface text-foreground [--wa-ink:var(--wa)] [--wa-title:color-mix(in_oklab,var(--color-foreground)_72%,var(--color-surface))] [--wa-muted:var(--color-muted-foreground)] [--wa-track:var(--color-muted)] [--wa-bg:var(--color-surface)]",
  tint: "bg-[color-mix(in_oklab,var(--wa)_13%,var(--color-surface))] text-foreground [--wa-ink:var(--wa)] [--wa-title:color-mix(in_oklab,var(--color-foreground)_72%,var(--color-surface))] [--wa-muted:var(--color-muted-foreground)] [--wa-track:color-mix(in_oklab,var(--wa)_18%,var(--color-surface))] [--wa-bg:color-mix(in_oklab,var(--wa)_13%,var(--color-surface))]",
  solid:
    "bg-(--wa) bg-[linear-gradient(155deg,color-mix(in_oklab,var(--wa),var(--color-paper)_8%),color-mix(in_oklab,var(--wa),var(--color-stage)_14%))] text-(--on-wa) [--wa-ink:var(--on-wa)] [--wa-title:color-mix(in_oklab,var(--on-wa)_85%,transparent)] [--wa-muted:color-mix(in_oklab,var(--on-wa)_78%,transparent)] [--wa-track:color-mix(in_oklab,var(--on-wa)_24%,transparent)] [--wa-bg:var(--wa)]",
}
