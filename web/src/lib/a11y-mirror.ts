import {
  menuActions,
  mirrorRoles,
  sameNode,
  type Bounds,
  type MirrorCustomAction,
  type MirrorMenuAction,
  type MirrorNode,
  type MirrorRole,
  type MirrorWindow,
  type MirrorWindowKind,
} from "@popcan/ui"

export type Politeness = "polite" | "assertive"
export type MirrorSource = "bridge" | "tree"
export type GlobalAction = "back" | "home" | "recents" | "notifications"

export interface WireNode {
  id: string
  key?: string
  role: string
  name?: string
  description?: string
  state?: string
  value?: string
  placeholder?: string
  bounds?: number[]
  checked?: boolean | "mixed"
  selected?: boolean
  expanded?: boolean
  disabled?: boolean
  required?: boolean
  invalid?: boolean
  error?: string
  password?: boolean
  textLength?: number
  multiLine?: boolean
  range?: { min: number; max: number; value: number }
  setSize?: number
  posInSet?: number
  actions?: string[]
  customActions?: MirrorCustomAction[]
  origin?: string
  children?: WireNode[]
}

export interface WireWindow {
  id: string
  kind: string
  app?: string
  package?: string
  title?: string
  nodes: WireNode[]
}

/** A voice command of the owner's for the app on the screen: an element to activate, or a touch in fractions of the screen. */
export interface AppCommand {
  phrase: string
  id?: string
  role?: string
  name?: string
  gesture?: AppGesture
}

export interface AppGesture {
  kind: "tap" | "longPress" | "swipe"
  x: number
  y: number
  x2?: number
  y2?: number
}

export type ServerMessage =
  | {
      type: "screen"
      source: MirrorSource
      windows: WireWindow[]
      truncated?: boolean
      paused?: string
      app?: string
      package?: string
      commands?: AppCommand[]
    }
  | { type: "state"; source: MirrorSource; readOnly: boolean; agent?: string; notifications?: boolean }
  | { type: "notifications" }
  | { type: "announce"; text: string; politeness?: Politeness }
  | { type: "focus"; id: string }
  | { type: "done"; seq: number }
  | { type: "error"; seq?: number; code: string }

export type MirrorStatus = "connecting" | "live" | "closed" | "off"

export interface MirrorState {
  status: MirrorStatus
  source?: MirrorSource
  windows: readonly MirrorWindow[]
  truncated: boolean
  paused: boolean
  pausedApp?: string
  /** The owner turned reading the screen off, for every app. */
  readingOff?: boolean
  readOnly: boolean
  agent?: string
  focusId?: string
  /** The package of the app on the screen. */
  package?: string
  commands: readonly AppCommand[]
  /** The key of each element, by id: what a fix of the owner names it by. */
  keys: Readonly<Record<string, string>>
  /** The socket says when the phone's notifications change, so the feed need not poll. */
  notifications: boolean
  /** Counts the changes to the phone's notifications the socket reported. */
  notificationChanges: number
}

export const initialMirror: MirrorState = {
  status: "connecting",
  windows: [],
  truncated: false,
  paused: false,
  readOnly: false,
  commands: [],
  keys: {},
  notifications: false,
  notificationChanges: 0,
}

const TYPES = new Set(["screen", "state", "announce", "focus", "done", "error", "notifications"])

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v)
}

export function parseMessage(raw: string): ServerMessage | null {
  let v: unknown
  try {
    v = JSON.parse(raw)
  } catch {
    return null
  }
  if (!isRecord(v) || typeof v.type !== "string" || !TYPES.has(v.type)) return null
  if (v.type === "screen" && !Array.isArray(v.windows)) return null
  if ((v.type === "announce" && typeof v.text !== "string") || (v.type === "focus" && typeof v.id !== "string"))
    return null
  return v as unknown as ServerMessage
}

const ROLES = new Set<string>(mirrorRoles)
const MENU = new Set<string>(menuActions)
const KINDS = new Set<string>(["app", "dialog", "system", "keyboard"])

function isRole(r: string): r is MirrorRole {
  return ROLES.has(r)
}

function isMenuAction(a: string): a is MirrorMenuAction {
  return MENU.has(a)
}

function isKind(k: string): k is MirrorWindowKind {
  return KINDS.has(k)
}

function bounds(b: number[] | undefined): Bounds | undefined {
  if (!b || b.length !== 4 || b.some((n) => !Number.isFinite(n))) return undefined
  return [b[0] ?? 0, b[1] ?? 0, b[2] ?? 0, b[3] ?? 0]
}

/** The kit's node for one the server sent; a password field says its length, never its text. */
export function toMirror(n: WireNode, password: (count: number) => string): MirrorNode {
  const actions = (n.actions ?? []).filter(isMenuAction)
  const out: MirrorNode = {
    id: n.id,
    role: isRole(n.role) ? n.role : "group",
    name: n.name,
    description: n.description,
    state: n.password && n.textLength !== undefined ? password(n.textLength) : n.state,
    value: n.password ? undefined : n.value,
    placeholder: n.placeholder,
    bounds: bounds(n.bounds),
    checked: n.checked,
    selected: n.selected,
    expanded: n.expanded,
    disabled: n.disabled,
    required: n.required,
    invalid: n.invalid,
    error: n.error,
    password: n.password,
    multiLine: n.multiLine,
    range: n.range,
    setSize: n.setSize,
    posInSet: n.posInSet,
    actions: actions.length ? actions : undefined,
    customActions: n.customActions?.length ? n.customActions : undefined,
    origin: n.origin === "guessed" || n.origin === "synthetic" ? n.origin : undefined,
    children: n.children?.map((c) => toMirror(c, password)),
  }
  for (const k of Object.keys(out) as (keyof MirrorNode)[]) if (out[k] === undefined) delete out[k]
  return out
}

export function toWindows(ws: readonly WireWindow[], password: (count: number) => string): MirrorWindow[] {
  const out: MirrorWindow[] = []
  for (const w of ws) {
    if (!isKind(w.kind)) continue
    const m: MirrorWindow = { id: w.id, kind: w.kind, nodes: w.nodes.map((n) => toMirror(n, password)) }
    if (w.app) m.app = w.app
    if (w.title) m.title = w.title
    out.push(m)
  }
  return out
}

/** Keeps every node that did not change as the same object, so the kit never draws it, or the one in focus, again. */
export function shareNodes(
  prev: readonly MirrorNode[] | undefined,
  next: readonly MirrorNode[],
): readonly MirrorNode[] {
  const before = new Map((prev ?? []).map((n) => [n.id, n]))
  let same = prev !== undefined && prev.length === next.length
  const out = next.map((n, i) => {
    const old = before.get(n.id)
    const children = n.children ? shareNodes(old?.children, n.children) : undefined
    const shared = children && children !== n.children ? { ...n, children } : n
    const kept = old && sameNode(old, shared) ? old : shared
    if (kept !== prev?.[i]) same = false
    return kept
  })
  return same && prev ? prev : out
}

export function shareWindows(prev: readonly MirrorWindow[], next: readonly MirrorWindow[]): readonly MirrorWindow[] {
  const before = new Map(prev.map((w) => [w.id, w]))
  let same = prev.length === next.length
  const out = next.map((w, i) => {
    const old = before.get(w.id)
    const nodes = shareNodes(old?.nodes, w.nodes)
    const kept =
      old && old.kind === w.kind && old.app === w.app && old.title === w.title && old.nodes === nodes
        ? old
        : { ...w, nodes }
    if (kept !== prev[i]) same = false
    return kept
  })
  return same ? prev : out
}

/** The key of every element the server named one for, by id. */
export function keysOf(ws: readonly WireWindow[]): Record<string, string> {
  const out: Record<string, string> = {}
  const walk = (ns: readonly WireNode[]) => {
    for (const n of ns) {
      if (n.key) out[n.id] = n.key
      if (n.children) walk(n.children)
    }
  }
  for (const w of ws) walk(w.nodes)
  return out
}

export const USER_FOCUS_HOLD_MS = 1500

export interface UserFocus {
  id: string
  at: number
}

/** The phone's focus moves the panel's only when the user has not just moved it elsewhere themselves. */
export function followsDeviceFocus(id: string, user: UserFocus | undefined, now: number): boolean {
  return !user || user.id === id || now - user.at >= USER_FOCUS_HOLD_MS
}

export function reduceMirror(s: MirrorState, m: ServerMessage, password: (count: number) => string): MirrorState {
  switch (m.type) {
    case "screen": {
      const windows = m.paused ? [] : shareWindows(s.windows, toWindows(m.windows, password))
      return {
        ...s,
        status: "live",
        source: m.source,
        windows,
        truncated: m.truncated ?? false,
        paused: !!m.paused,
        pausedApp: m.paused ? m.app : undefined,
        readingOff: m.paused === "off",
        package: m.paused ? undefined : m.package,
        commands: m.paused ? [] : (m.commands ?? []),
        keys: m.paused ? {} : keysOf(m.windows),
      }
    }
    case "state":
      return {
        ...s,
        source: m.source,
        readOnly: m.readOnly,
        agent: m.agent || undefined,
        notifications: m.notifications === true,
      }
    case "focus":
      return { ...s, focusId: m.id }
    case "notifications":
      return { ...s, notificationChanges: s.notificationChanges + 1 }
    default:
      return s
  }
}

const top = (ws: readonly MirrorWindow[]) => ws.find((w) => w.kind === "dialog") ?? ws.find((w) => w.kind === "app")

/** What to say when the phone shows another app or window: its app and title, or nothing. */
export function windowChange(
  prev: readonly MirrorWindow[],
  next: readonly MirrorWindow[],
): { app: string; title: string } | undefined {
  const a = top(prev)
  const b = top(next)
  if (!b || (a && a.id === b.id && a.title === b.title && a.app === b.app)) return undefined
  return { app: b.app ?? "", title: b.title ?? "" }
}

export type FailureCode =
  | "stale"
  | "readOnly"
  | "notFound"
  | "unsupported"
  | "rejected"
  | "busy"
  | "failed"
  | "secure"
  | "unset"
  | "cloud"
  | "nothing"

export function failureOf(code: string): FailureCode {
  switch (code) {
    case "stale":
    case "unsupported":
    case "rejected":
    case "busy":
    case "secure":
    case "unset":
    case "cloud":
    case "nothing":
      return code
    case "read_only":
      return "readOnly"
    case "not_found":
      return "notFound"
    default:
      return "failed"
  }
}

export function a11yPath(display: number): string {
  return `/api/v1/device/displays/${display}/a11y`
}
