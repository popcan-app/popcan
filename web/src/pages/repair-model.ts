import type { MirrorNode, MirrorWindow } from "@popcan/ui"
import type { A11yFix, A11yGesture, InboxItem, InboxListOutBody } from "../api/api.gen"
import type { MessageKey } from "../i18n"

export const FIX_ROLES = [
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
export type FixRole = (typeof FIX_ROLES)[number]

export const roleKey = (r: FixRole) => `a11y.fix.roleOf.${r}` as MessageKey

export const COMMAND_ACTIONS = ["element", "tap", "longPress", "swipe"] as const
export type CommandAction = (typeof COMMAND_ACTIONS)[number]
export const SWIPE_WAYS = ["up", "down", "left", "right"] as const
export type SwipeWay = (typeof SWIPE_WAYS)[number]
export const MAX_GROUP = 50
const SWIPE_LENGTH = 0.3

export interface FixAnswers {
  name: string
  role: string
  hide: boolean
  phrase: string
  /** What the phrase does: activate the element, or touch the screen at x and y, in percent of it. */
  action?: CommandAction
  x?: number
  y?: number
  way?: SwipeWay
  /** Keys of the siblings to wrap into one element with this one, under the name. */
  group?: readonly string[]
}

const unit = (n: number) => Math.round(Math.min(1, Math.max(0, n)) * 1000) / 1000

/** The touch a command makes at x and y in percent of the screen; a swipe goes a third of it the chosen way. */
export function gestureOf(action: Exclude<CommandAction, "element">, x: number, y: number, way: SwipeWay): A11yGesture {
  const gx = unit(x / 100)
  const gy = unit(y / 100)
  if (action !== "swipe") return { kind: action, x: gx, y: gy }
  const dx = way === "left" ? -SWIPE_LENGTH : way === "right" ? SWIPE_LENGTH : 0
  const dy = way === "up" ? -SWIPE_LENGTH : way === "down" ? SWIPE_LENGTH : 0
  return { kind: "swipe", x: gx, y: gy, x2: unit(gx + dx), y2: unit(gy + dy) }
}

/** The fixes a dialog's answers make, against what the element shows now. */
export function fixesOf(
  pkg: string,
  key: string,
  now: { name: string; role: string },
  next: FixAnswers,
): Omit<A11yFix, "id" | "createdAt">[] {
  if (next.hide) return [{ package: pkg, kind: "hide", target: key }]
  const out: Omit<A11yFix, "id" | "createdAt">[] = []
  const name = next.name.trim()
  const group = (next.group ?? []).filter((k) => k !== key).slice(0, MAX_GROUP - 1)
  if (group.length > 0 && name) out.push({ package: pkg, kind: "group", targets: [key, ...group], name })
  else if (name && name !== now.name) out.push({ package: pkg, kind: "rename", target: key, name })
  if (next.role !== now.role) out.push({ package: pkg, kind: "role", target: key, role: next.role })
  const phrase = next.phrase.trim()
  const action = next.action ?? "element"
  if (!phrase) return out
  if (action === "element") out.push({ package: pkg, kind: "command", target: key, phrase })
  else
    out.push({
      package: pkg,
      kind: "command",
      phrase,
      gesture: gestureOf(action, next.x ?? 50, next.y ?? 50, next.way ?? "up"),
    })
  return out
}

function parentOf(nodes: readonly MirrorNode[], id: string): readonly MirrorNode[] | undefined {
  for (const n of nodes) {
    if (n.id === id) return nodes
    const found = n.children ? parentOf(n.children, id) : undefined
    if (found) return found
  }
  return undefined
}

/** The elements beside one, which a group may wrap together with it. */
export function siblingsOf(windows: readonly MirrorWindow[], id: string): MirrorNode[] {
  for (const w of windows) {
    const list = parentOf(w.nodes, id)
    if (list) return list.filter((n) => n.id !== id)
  }
  return []
}

/** Where an element's centre is, in whole percent of the screen the elements cover; undefined without bounds. */
export function centreOf(windows: readonly MirrorWindow[], node: MirrorNode): { x: number; y: number } | undefined {
  let width = 0
  let height = 0
  const walk = (ns: readonly MirrorNode[]) => {
    for (const n of ns) {
      if (n.bounds) {
        width = Math.max(width, n.bounds[2])
        height = Math.max(height, n.bounds[3])
      }
      if (n.children) walk(n.children)
    }
  }
  for (const w of windows) walk(w.nodes)
  const b = node.bounds
  if (!b || width <= 0 || height <= 0) return undefined
  return { x: Math.round(((b[0] + b[2]) / 2 / width) * 100), y: Math.round(((b[1] + b[3]) / 2 / height) * 100) }
}

/** The one pending approval whose voice code is these digits, or why there is none. */
export function byVoiceCode(items: readonly InboxItem[], code: string): InboxItem | "none" | "many" {
  const found = items.filter((i) => i.kind === "approval" && i.status === "pending" && i.voiceCode === code)
  if (found.length === 0) return "none"
  if (found.length > 1) return "many"
  return found[0] ?? "none"
}

export const WAITING_PAGE = 200
const MAX_PAGES = 50

/** Every item that waits for the owner, page by page, so a voice code finds a card however many wait. */
export async function allWaiting(
  list: (cursor: string | undefined) => Promise<InboxListOutBody>,
): Promise<InboxItem[]> {
  const out: InboxItem[] = []
  let cursor: string | undefined
  for (let i = 0; i < MAX_PAGES; i++) {
    const page = await list(cursor)
    out.push(...page.items)
    if (!page.next || page.next === cursor) break
    cursor = page.next
  }
  return out
}

/** "4 2" for "42": how the panel shows and says a voice code. */
export const spokenCode = (code: string) => code.split("").join(" ")

/** What a fix's key shows a person: the view id's name, the element's name, or the key itself. */
export function targetName(key: string): string {
  if (key.startsWith("v:")) {
    const id = key.slice(2).replace(/#\d+$/, "")
    return id.slice(id.lastIndexOf("/") + 1) || id
  }
  if (key.startsWith("t:")) {
    const rest = key.slice(2).replace(/#\d+$/, "")
    const at = rest.indexOf(":")
    return at >= 0 ? rest.slice(at + 1) : rest
  }
  return key
}

/** The fixes by app, apps in name order, each app's fixes oldest first. */
export function byApp(fixes: readonly A11yFix[]): [string, A11yFix[]][] {
  const m = new Map<string, A11yFix[]>()
  for (const f of fixes) m.set(f.package, [...(m.get(f.package) ?? []), f])
  return [...m.entries()]
    .map(([p, list]): [string, A11yFix[]] => [p, list.toSorted((a, b) => a.createdAt - b.createdAt)])
    .toSorted((a, b) => a[0].localeCompare(b[0]))
}
