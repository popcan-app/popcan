import type { CSSProperties } from "react"
import { appInk, hashName, isPaint, paintInk, type AppColor } from "../launcher/tint"
import { paintStyle } from "../widgets/wallet-face"
import { appFill, appInkClass } from "./app-fill"

export const offerColors = ["teal", "slate", "green", "indigo", "emerald"] as const satisfies readonly AppColor[]

export function offerColor(key: string): AppColor {
  return offerColors[hashName(key) % offerColors.length] ?? "teal"
}

export interface OfferColors {
  color?: AppColor
  paint?: string
}

export function offerFill(
  key: string,
  { color, paint }: OfferColors,
): {
  className: string
  ink: "light" | "dark"
  style?: CSSProperties
} {
  if (!color && isPaint(paint)) {
    const ink = paintInk(paint)
    return {
      className: `bg-(--wf) ${ink === "dark" ? "text-app-ink-dark" : "text-app-ink"}`,
      ink,
      style: paintStyle(paint),
    }
  }
  const own = color ?? offerColor(key)
  return { className: `${appFill[own]} ${appInkClass(own)}`, ink: appInk(own) }
}
