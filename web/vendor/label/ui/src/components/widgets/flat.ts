import { appPaints, cardPaint } from "@popcan/tokens/app-paint"
import type { CSSProperties } from "react"
import { appInk, isPaint, paintInk, type AppColor } from "../launcher/tint"
import { cn } from "../../lib/utils"
import type { WidgetAccent } from "./accent"

/** An app colour, or the owner's own `#rrggbb`. */
export type WidgetColor = AppColor | `#${string}`

/** The flat colour of a widget that was saved with an accent. */
export const widgetAccentColors: Record<WidgetAccent, AppColor> = {
  primary: "indigo",
  brand: "teal",
  agent: "violet",
  ok: "green",
  warn: "amber",
  danger: "red",
}

export interface FlatSurface {
  className: string
  style: CSSProperties
}

const isNamed = (color: string): color is AppColor => Object.hasOwn(appPaints, color)

/** Every part of a flat card reads its colours from here, so its text is 4.5:1 on the ground and on the panel. */
export function flatSurface(color: string | undefined): FlatSurface | undefined {
  if (color === undefined) return undefined
  const named = isNamed(color)
  if (!named && !isPaint(color)) return undefined
  const ink = named ? appInk(color) : paintInk(color)
  const { ground, panel } = cardPaint(named ? appPaints[color] : color, ink)
  return {
    className: cn(
      "bg-(--wa-bg) text-(--wa-ink) shadow-none [--on-wa:var(--wa-ink)] [--wa-muted:var(--wa-ink)] [--wa-title:var(--wa-ink)] [--wa-track:color-mix(in_oklab,var(--wa-ink)_26%,transparent)] [--wa:var(--wa-ink)]",
      "[&_:focus-visible]:outline-2! [&_:focus-visible]:outline-(--wa-ink)! [&_:focus-visible]:outline-solid!",
      ink === "dark" ? "[--wa-ink:var(--color-app-ink-dark)]" : "[--wa-ink:var(--color-app-ink)]",
    ),
    style: { "--wa-bg": ground, "--wa-panel": panel } as CSSProperties,
  }
}
