export type Bounds = readonly [left: number, top: number, right: number, bottom: number]

export interface MirrorRect {
  left: number | string
  top: number | string
  width: number | string
  height: number | string
}

export type Project = (bounds: Bounds) => MirrorRect

export const mirrorRoles = [
  "button",
  "link",
  "checkbox",
  "switch",
  "radio",
  "slider",
  "progressbar",
  "textbox",
  "tab",
  "heading",
  "text",
  "image",
  "list",
  "listitem",
  "tablist",
  "pane",
  "group",
] as const

export type MirrorRole = (typeof mirrorRoles)[number]

export const menuActions = [
  "longClick",
  "expand",
  "collapse",
  "dismiss",
  "copy",
  "cut",
  "paste",
  "scrollForward",
  "scrollBackward",
] as const

export type MirrorMenuAction = (typeof menuActions)[number]

export type MirrorAction = "click" | "setText" | "commit" | "setProgress" | "focus" | "custom" | MirrorMenuAction

export interface MirrorActArgs {
  text?: string
  value?: number
  customId?: number
}

export interface MirrorCustomAction {
  id: number
  label: string
}

export interface MirrorRange {
  min: number
  max: number
  value: number
  step?: number
  text?: string
}

export type MirrorOrigin = "guessed" | "synthetic"

export interface MirrorNode {
  id: string
  role: MirrorRole
  name?: string
  description?: string
  state?: string
  value?: string
  placeholder?: string
  bounds?: Bounds
  checked?: boolean | "mixed"
  selected?: boolean
  expanded?: boolean
  disabled?: boolean
  required?: boolean
  invalid?: boolean
  error?: string
  password?: boolean
  multiLine?: boolean
  level?: number
  range?: MirrorRange
  setSize?: number
  posInSet?: number
  actions?: readonly MirrorMenuAction[]
  customActions?: readonly MirrorCustomAction[]
  origin?: MirrorOrigin
  children?: readonly MirrorNode[]
}

export type MirrorWindowKind = "app" | "dialog" | "system" | "keyboard"

export interface MirrorWindow {
  id: string
  kind: MirrorWindowKind
  app?: string
  title?: string
  nodes: readonly MirrorNode[]
}

export type ScrollDirection = "forward" | "backward"

const actionable = new Set<MirrorRole>(["button", "link", "checkbox", "switch", "radio", "slider", "textbox", "tab"])
const readable = new Set<MirrorRole>(["heading", "text", "image", "progressbar"])

export function isActionable(node: MirrorNode): boolean {
  return actionable.has(node.role)
}

export function isLeaf(node: MirrorNode): boolean {
  return actionable.has(node.role) || readable.has(node.role)
}

export function foldedText(node: MirrorNode): string {
  const own = node.name?.trim()
  if (own) return own
  return (node.children ?? [])
    .map((child) => foldedText(child))
    .filter(Boolean)
    .join(" ")
}

export function menuItemsOf(node: MirrorNode): { actions: MirrorMenuAction[]; custom: MirrorCustomAction[] } {
  if (!isLeaf(node)) return { actions: [], custom: [] }
  const actions = menuActions.filter(
    (action) => node.actions?.includes(action) && action !== "scrollForward" && action !== "scrollBackward",
  )
  return { actions, custom: [...(node.customActions ?? [])] }
}

export interface CursorStop {
  id: string
  scroller?: string
  canScrollForward?: boolean
  canScrollBackward?: boolean
}

function shown(node: MirrorNode): boolean {
  if (!isLeaf(node)) return true
  if (node.role === "image") return Boolean(node.name?.trim())
  if (node.role === "text") return Boolean(node.name?.trim())
  return true
}

export function cursorStops(windows: readonly MirrorWindow[]): CursorStop[] {
  const stops: CursorStop[] = []
  const walk = (nodes: readonly MirrorNode[], scroller?: MirrorNode) => {
    for (const node of nodes) {
      if (isLeaf(node)) {
        if (!shown(node)) continue
        stops.push(
          scroller
            ? {
                id: node.id,
                scroller: scroller.id,
                canScrollForward: scroller.actions?.includes("scrollForward") ?? false,
                canScrollBackward: scroller.actions?.includes("scrollBackward") ?? false,
              }
            : { id: node.id },
        )
        continue
      }
      const scrolls = node.actions?.some((action) => action === "scrollForward" || action === "scrollBackward")
      walk(node.children ?? [], scrolls ? node : scroller)
    }
  }
  for (const window of windows) walk(window.nodes)
  return stops
}

export type CursorMove = "next" | "previous" | "first" | "last"

export type CursorResult =
  | { kind: "move"; index: number }
  | { kind: "more"; direction: ScrollDirection; scroller: string }

export function moveCursor(stops: readonly CursorStop[], from: number, move: CursorMove): CursorResult | null {
  if (stops.length === 0) return null
  if (move === "first") return { kind: "move", index: 0 }
  if (move === "last") return { kind: "move", index: stops.length - 1 }
  const current = stops[from]
  const next = move === "next" ? from + 1 : from - 1
  const target = stops[next]
  if (current?.scroller && target?.scroller !== current.scroller) {
    if (move === "next" && current.canScrollForward) {
      return { kind: "more", direction: "forward", scroller: current.scroller }
    }
    if (move === "previous" && current.canScrollBackward) {
      return { kind: "more", direction: "backward", scroller: current.scroller }
    }
  }
  if (!target) return null
  return { kind: "move", index: next }
}

export function sameNode(a: MirrorNode, b: MirrorNode): boolean {
  if (a === b) return true
  const keys = new Set([...Object.keys(a), ...Object.keys(b)]) as Set<keyof MirrorNode>
  for (const key of keys) {
    const left = a[key]
    const right = b[key]
    if (left === right) continue
    if (key === "children") {
      const l = (left ?? []) as readonly MirrorNode[]
      const r = (right ?? []) as readonly MirrorNode[]
      if (l.length !== r.length || l.some((child, index) => !sameNode(child, r[index] as MirrorNode))) return false
      continue
    }
    if (JSON.stringify(left) !== JSON.stringify(right)) return false
  }
  return true
}

const percent = (value: number, of: number) => `${of > 0 ? (value / of) * 100 : 0}%`

export function projectInto(size: { width: number; height: number }): Project {
  return ([left, top, right, bottom]) => ({
    left: percent(left, size.width),
    top: percent(top, size.height),
    width: percent(Math.max(0, right - left), size.width),
    height: percent(Math.max(0, bottom - top), size.height),
  })
}

export function rangeStep(range: MirrorRange): number {
  if (range.step && range.step > 0) return range.step
  const span = range.max - range.min
  return span > 0 ? span / 20 : 1
}

export function clampRange(range: MirrorRange, value: number): number {
  return Math.min(range.max, Math.max(range.min, value))
}

export function findNode(windows: readonly MirrorWindow[], id: string): MirrorNode | undefined {
  const walk = (nodes: readonly MirrorNode[]): MirrorNode | undefined => {
    for (const node of nodes) {
      if (node.id === id) return node
      const found = walk(node.children ?? [])
      if (found) return found
    }
    return undefined
  }
  for (const window of windows) {
    const found = walk(window.nodes)
    if (found) return found
  }
  return undefined
}

export type MirrorDomPart = "error" | "pane" | "window"

export function mirrorDomId(prefix: string, id: string, part: MirrorDomPart): string {
  const safe = id.replace(/[^A-Za-z0-9-]/gu, (char) => `_${char.codePointAt(0)?.toString(16)}_`)
  return `${prefix}-${safe}-${part}`
}
