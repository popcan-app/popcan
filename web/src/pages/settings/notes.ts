import type { SettingsMapItem } from "@popcan/ui"
import { t } from "../../i18n"
import type { Settings } from "../../lib/settings"
import { languageName } from "./general"
import type { SettingsPageId } from "./map"
import { READING } from "./reading"

export interface MapNote {
  /** Something to see to. It takes the place of the value and stands in both lists. */
  mark?: SettingsMapItem["mark"]
  /** What is set now, in words. */
  value?: string
}

/** What the list of a narrow screen says beside the name of a page. Only what the server really answered. */
export function useMapNotes(s: Settings): Partial<Record<SettingsPageId, MapNote>> {
  if (!s.ready) return {}
  const reading = READING.find((r) => r === s.get("a11y.reading"))
  const origin = s.get("server.origin")
  const paused = s.def("agents.work") !== undefined && s.get("agents.work") === "false"
  return {
    agents: { mark: paused ? { status: "warn", label: t("settings.map.paused") } : undefined },
    general: { value: languageName(s.get("panel.language")) },
    accessibility: { value: reading && t(`settings.accessibility.reading.${reading}.label`) },
    address: { value: URL.canParse(origin) ? new URL(origin).host : undefined },
  }
}
