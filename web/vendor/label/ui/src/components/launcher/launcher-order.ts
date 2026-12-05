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

export type MoveDirection = "up" | "down"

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

export function canMove(sections: readonly LauncherSection[], appId: string): { up: boolean; down: boolean } {
  const at = findApp(sections, appId)
  if (!at) return { up: false, down: false }
  const last = sections.length - 1
  const size = sections[at.section]?.apps.length ?? 0
  return {
    up: at.index > 0 || at.section > 0,
    down: at.index < size - 1 || at.section < last,
  }
}

export function moveApp(
  sections: readonly LauncherSection[],
  appId: string,
  direction: MoveDirection,
): readonly LauncherSection[] {
  const at = findApp(sections, appId)
  if (!at) return sections
  const from = sections[at.section]
  const app = from?.apps[at.index]
  if (!from || !app) return sections
  const size = from.apps.length

  if (direction === "up" && at.index > 0) {
    return sections.map((section, i) =>
      i === at.section ? { ...section, apps: swap(section.apps, at.index, at.index - 1) } : section,
    )
  }
  if (direction === "down" && at.index < size - 1) {
    return sections.map((section, i) =>
      i === at.section ? { ...section, apps: swap(section.apps, at.index, at.index + 1) } : section,
    )
  }

  const target = direction === "up" ? at.section - 1 : at.section + 1
  if (target < 0 || target >= sections.length) return sections
  return sections.map((section, i) => {
    if (i === at.section) return { ...section, apps: section.apps.filter((_, j) => j !== at.index) }
    if (i === target) return { ...section, apps: direction === "up" ? [...section.apps, app] : [app, ...section.apps] }
    return section
  })
}

function swap<T>(items: readonly T[], a: number, b: number): T[] {
  const next = [...items]
  const first = next[a]
  const second = next[b]
  if (first === undefined || second === undefined) return next
  next[a] = second
  next[b] = first
  return next
}

export function setAppHidden(
  sections: readonly LauncherSection[],
  appId: string,
  hidden: boolean,
): readonly LauncherSection[] {
  const at = findApp(sections, appId)
  if (!at) return sections
  const current = sections[at.section]?.apps[at.index]
  if (!current || Boolean(current.hidden) === hidden) return sections
  return sections.map((section, i) =>
    i === at.section
      ? { ...section, apps: section.apps.map((app, j) => (j === at.index ? { ...app, hidden } : app)) }
      : section,
  )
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

export function capSections(sections: readonly LauncherSection[], maxItems: number): CappedSections {
  let left = Number.isNaN(maxItems) ? 0 : Math.max(0, Math.floor(maxItems))
  let hidden = 0
  const shown = sections.map((section) => {
    const kept = section.apps.slice(0, left)
    left -= kept.length
    hidden += section.apps.length - kept.length
    return kept.length === section.apps.length ? section : { ...section, apps: kept }
  })
  return { sections: shown, hidden }
}
