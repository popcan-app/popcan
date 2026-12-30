import type { Status } from "@popcan/ui"
import type { Hole, HoleThing } from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { settingsPath } from "./map"

const KINDS = {
  popcan: "settings.holes.kind.popcan",
  skill: "settings.holes.kind.skill",
  service: "settings.holes.kind.service",
  widget: "settings.holes.kind.widget",
  page: "settings.holes.kind.page",
} as const

export const kindName = (kind: string) =>
  t(Object.hasOwn(KINDS, kind) ? KINDS[kind as keyof typeof KINDS] : "settings.holes.kind.other")

export const HOLE_ERRORS: Readonly<Record<string, MessageKey>> = {
  off: "settings.holes.error.off",
  nothing: "settings.holes.error.nothing",
  "no-agent": "settings.holes.error.noAgent",
  busy: "settings.holes.error.busy",
}

export const thingKey = (x: Pick<HoleThing, "kind" | "id">) => `${x.kind}:${x.id}`

export const holePath = (x: Pick<HoleThing, "kind" | "id">) =>
  `${settingsPath("system/hole")}/${encodeURIComponent(thingKey(x))}`

export const isOpen = (x: HoleThing) => x.state === "open" && !x.away

export const isSmall = (x: HoleThing) => x.state === "quiet" || (x.state === "open" && x.away)

export function whyOf(x: HoleThing): string {
  const urgent = x.holes.filter((h) => h.urgent)
  if (urgent.some((h) => h.malicious)) return t("settings.holes.why.malicious")
  if (urgent.some((h) => h.attacked)) return t("settings.holes.why.attacked")
  return t(urgent.length > 0 ? "settings.holes.why.critical" : "settings.holes.why.quiet")
}

export function stateOf(x: HoleThing): { status: Status; text: string } {
  if (x.away) return { status: "off", text: t("settings.holes.state.hidden") }
  if (x.chat) return { status: "busy", text: t("settings.holes.state.agent") }
  return {
    status: x.state === "open" ? "error" : "off",
    text: x.do ? t(`settings.holes.do.${x.do}`) : "",
  }
}

export const looked = (x: HoleThing) =>
  t(x.state === "unchecked" || x.unchecked > 0 ? "settings.holes.packagesNot" : "settings.holes.packages", {
    count: x.packages,
  })

export function factsOf(h: Hole): string {
  const version = h.fixed
    ? t("settings.holes.fact.fixed", { version: h.version, fixed: h.fixed })
    : h.malicious
      ? t("settings.holes.fact.version", { version: h.version })
      : t("settings.holes.fact.open", { version: h.version })
  return [
    version,
    ...(h.malicious
      ? [t("settings.holes.fact.malicious")]
      : [t("settings.holes.fact.severity", { level: h.severity })]),
    ...(h.attacked ? [t("settings.holes.fact.attacked")] : []),
    ...(h.pinned ? [] : [t("settings.holes.fact.brought")]),
  ].join(", ")
}
