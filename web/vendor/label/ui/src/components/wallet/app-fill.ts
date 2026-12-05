import { appInk, type AppColor } from "../launcher/tint"

export const appFill: Record<AppColor, string> = {
  green: "bg-app-green",
  amber: "bg-app-amber",
  blue: "bg-app-blue",
  yellow: "bg-app-yellow",
  violet: "bg-app-violet",
  teal: "bg-app-teal",
  orange: "bg-app-orange",
  slate: "bg-app-slate",
  pink: "bg-app-pink",
  red: "bg-app-red",
  sky: "bg-app-sky",
  emerald: "bg-app-emerald",
  indigo: "bg-app-indigo",
  purple: "bg-app-purple",
  gold: "bg-app-gold",
  charcoal: "bg-app-charcoal",
  brown: "bg-app-brown",
}

export function appInkClass(color: AppColor): string {
  return appInk(color) === "dark" ? "text-app-ink-dark" : "text-app-ink"
}
