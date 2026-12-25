import type { AppColor } from "./tint"

export type LauncherActivityTone = "agent" | "primary" | "ok" | "warn"

export interface LauncherApp {
  id: string
  name: string
  src?: string
  color?: AppColor
  hidden?: boolean
  running?: boolean
  blocked?: boolean
  system?: boolean
  activity?: { label: string; tone?: LauncherActivityTone }
}

export interface LauncherSection {
  id: string
  title?: string
  apps: readonly LauncherApp[]
}

export interface AppPosition {
  section: number
  index: number
}

export function findApp(sections: readonly LauncherSection[], appId: string): AppPosition | null {
  for (let section = 0; section < sections.length; section++) {
    const index = sections[section]?.apps.findIndex((app) => app.id === appId) ?? -1
    if (index !== -1) return { section, index }
  }
  return null
}

export interface CappedSections {
  sections: readonly LauncherSection[]
  hidden: number
}

export function visibleSections(sections: readonly LauncherSection[], maxTiles: number): CappedSections {
  const cap = Number.isNaN(maxTiles) ? 0 : Math.max(0, Math.floor(maxTiles))
  let left = cap
  let hidden = 0
  const shown: LauncherSection[] = []
  for (const section of sections) {
    const apps = section.apps.filter((app) => !app.hidden)
    const kept = apps.slice(0, left)
    hidden += apps.length - kept.length
    left -= kept.length
    if (kept.length > 0) shown.push({ ...section, apps: kept })
  }
  return { sections: shown, hidden }
}

export function positionOf(
  sections: readonly LauncherSection[],
  appId: string,
): { position: number; total: number; section: LauncherSection } | null {
  const at = findApp(sections, appId)
  const section = at ? sections[at.section] : undefined
  if (!at || !section) return null
  return { position: at.index + 1, total: section.apps.length, section }
}
