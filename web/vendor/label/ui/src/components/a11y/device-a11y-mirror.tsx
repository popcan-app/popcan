import { ContextMenu as ContextMenuPrimitive } from "radix-ui"
import {
  createContext,
  memo,
  use,
  useCallback,
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type ComponentProps,
  type CSSProperties,
  type KeyboardEvent,
  type MouseEvent as ReactMouseEvent,
  type ReactNode,
} from "react"
import { cn } from "../../lib/utils"
import { ContextMenuContent, ContextMenuItem, ContextMenuSeparator } from "../context-menu"
import { Tag } from "../tag"
import {
  clampRange,
  cursorStops,
  findNode,
  foldedText,
  isActionable,
  isLeaf,
  menuItemsOf,
  moveCursor,
  rangeStep,
  sameNode,
  type CursorMove,
  type MirrorAction,
  type MirrorActArgs,
  type MirrorMenuAction,
  type MirrorNode,
  type MirrorWindow,
  type MirrorWindowKind,
  type Project,
  type ScrollDirection,
} from "./mirror"

export interface DeviceA11yMirrorLabels {
  label: string
  empty: string
  paused: (app: string) => string
  truncated: string
  unlabelled: string
  window: (app: string, title: string) => string
  windowKinds: Record<MirrorWindowKind, string>
  guessed: string
  guessedMark: string
  synthetic: string
  syntheticMark: string
  selected: string
  image: string
  menu: (name: string) => string
  actions: Record<MirrorMenuAction, string>
  fixLabel: string
}

export const deviceA11yMirrorLabels: DeviceA11yMirrorLabels = {
  label: "Phone screen",
  empty: "Nothing on the phone's screen yet",
  paused: (app) =>
    app ? `The screen reader view is off while ${app} is open` : "The screen reader view is off in this app",
  truncated: "Only part of the screen is shown",
  unlabelled: "No label",
  window: (app, title) => (app && title && app !== title ? `${app} · ${title}` : app || title),
  windowKinds: { app: "App", dialog: "Dialog", system: "System", keyboard: "Keyboard" },
  guessed: "Guessed label",
  guessedMark: "Guessed",
  synthetic: "Found in the screen image",
  syntheticMark: "From image",
  selected: "Selected",
  image: "Image",
  menu: (name) => (name ? `Actions for ${name}` : "Actions"),
  actions: {
    longClick: "Long press",
    expand: "Expand",
    collapse: "Collapse",
    dismiss: "Dismiss",
    copy: "Copy",
    cut: "Cut",
    paste: "Paste",
    scrollForward: "Scroll forward",
    scrollBackward: "Scroll back",
  },
  fixLabel: "Fix label",
}

export type MirrorLayout = "overlay" | "text"

export interface DeviceA11yMirrorProps extends Omit<ComponentProps<"section">, "children" | "onFocus"> {
  windows: readonly MirrorWindow[]
  layout?: MirrorLayout
  project?: Project
  focusId?: string
  paused?: boolean
  pausedApp?: string
  truncated?: boolean
  onAct: (id: string, action: MirrorAction, args?: MirrorActArgs) => void
  onFocus?: (id: string) => void
  onNeedMore?: (direction: ScrollDirection, scroller: string) => void
  onFixLabel?: (id: string) => void
  labels?: Partial<DeviceA11yMirrorLabels>
}

interface MirrorContextValue {
  layout: MirrorLayout
  project?: Project
  labels: DeviceA11yMirrorLabels
  idPrefix: string
  act: (id: string, action: MirrorAction, args?: MirrorActArgs) => void
  register: (id: string, element: HTMLElement) => void
  unregister: (id: string, element: HTMLElement) => void
}

const MirrorContext = createContext<MirrorContextValue | null>(null)

function useMirror(): MirrorContextValue {
  const value = use(MirrorContext)
  if (!value) throw new Error("mirror parts render inside DeviceA11yMirror")
  return value
}

const domId = (prefix: string, id: string, part: string) => `${prefix}-${id.replace(/[^\w-]/g, "_")}-${part}`

function description(node: MirrorNode, labels: DeviceA11yMirrorLabels, orphanTab: boolean): string | undefined {
  const parts = [
    node.state,
    node.description,
    orphanTab && node.selected ? labels.selected : undefined,
    node.origin === "guessed" ? labels.guessed : undefined,
    node.origin === "synthetic" ? labels.synthetic : undefined,
  ].filter((part): part is string => Boolean(part?.trim()))
  return parts.length > 0 ? parts.join(", ") : undefined
}

function useRegister(id: string) {
  const { register, unregister } = useMirror()
  return useCallback(
    (element: HTMLElement | null) => {
      if (!element) return undefined
      register(id, element)
      return () => unregister(id, element)
    },
    [id, register, unregister],
  )
}

const overlayLeaf =
  "pointer-events-none absolute overflow-hidden rounded-sm bg-transparent text-transparent outline-hidden select-none focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-primary data-origin:border data-origin:border-dashed data-origin:border-agent"

const textControl =
  "inline-flex min-h-8 max-w-full min-w-0 items-center gap-2 rounded-md border border-control bg-surface px-2.5 py-1 text-start text-sm text-foreground not-aria-disabled:hover:bg-hover aria-disabled:opacity-45"

function OriginMark({ node }: { node: MirrorNode }) {
  const { layout, labels } = useMirror()
  if (!node.origin || layout === "overlay") return null
  return (
    <Tag data-slot="device-a11y-mirror-origin" aria-hidden size="sm" tone="agent">
      {node.origin === "guessed" ? labels.guessedMark : labels.syntheticMark}
    </Tag>
  )
}

function Indicator({ node }: { node: MirrorNode }) {
  const { layout } = useMirror()
  if (layout === "overlay") return null
  const on = node.checked === true
  const mixed = node.checked === "mixed"
  if (node.role === "switch") {
    return (
      <span
        aria-hidden
        data-on={on || undefined}
        className="flex h-4 w-7 shrink-0 items-center rounded-full border border-control bg-muted p-px data-on:justify-end data-on:border-primary data-on:bg-primary"
      >
        <span className="size-3 rounded-full bg-foreground in-data-on:bg-primary-foreground" />
      </span>
    )
  }
  return (
    <span
      aria-hidden
      data-on={on || mixed || undefined}
      className={cn(
        "grid size-4 shrink-0 place-items-center border border-control text-2xs leading-none text-primary-foreground data-on:border-primary data-on:bg-primary",
        node.role === "radio" ? "rounded-full" : "rounded-sm",
      )}
    >
      {mixed ? "–" : on ? "✓" : null}
    </span>
  )
}

interface LeafProps {
  node: MirrorNode
  parent?: "list" | "tablist"
}

function rectStyle(node: MirrorNode, project: Project | undefined, layout: MirrorLayout): CSSProperties | undefined {
  if (layout !== "overlay" || !project || !node.bounds) return undefined
  return project(node.bounds)
}

function ButtonLeaf({ node, parent }: LeafProps) {
  const { layout, project, labels, act } = useMirror()
  const ref = useRegister(node.id)
  const name = foldedText(node) || labels.unlabelled
  const orphanTab = node.role === "tab" && parent !== "tablist"
  const role = node.role === "button" || orphanTab ? undefined : node.role === "link" ? "link" : (node.role as string)
  const checked =
    node.role === "checkbox"
      ? node.checked === "mixed"
        ? "mixed"
        : Boolean(node.checked)
      : node.role === "switch" || node.role === "radio"
        ? node.checked === true
        : undefined
  return (
    <button
      ref={ref}
      type="button"
      tabIndex={-1}
      data-node-id={node.id}
      data-origin={node.origin}
      role={role}
      aria-checked={checked}
      aria-selected={node.role === "tab" && !orphanTab ? Boolean(node.selected) : undefined}
      aria-expanded={node.expanded}
      aria-disabled={node.disabled || undefined}
      aria-label={layout === "overlay" ? name : undefined}
      aria-description={description(node, labels, orphanTab)}
      style={rectStyle(node, project, layout)}
      className={
        layout === "overlay"
          ? overlayLeaf
          : cn(
              textControl,
              node.role === "link" && "border-transparent bg-transparent px-0 text-primary underline",
              node.role === "tab" && node.selected && "border-primary",
            )
      }
      onClick={() => {
        if (!node.disabled) act(node.id, "click")
      }}
    >
      {layout === "text" && (
        <>
          {(node.role === "checkbox" || node.role === "switch" || node.role === "radio") && <Indicator node={node} />}
          <span className="min-w-0 [overflow-wrap:anywhere]" dir="auto">
            {name}
          </span>
          <OriginMark node={node} />
        </>
      )}
    </button>
  )
}

function SliderLeaf({ node }: LeafProps) {
  const { layout, project, labels, act } = useMirror()
  const ref = useRegister(node.id)
  const range = node.range ?? { min: 0, max: 100, value: 0 }
  const name = foldedText(node) || labels.unlabelled
  const share = range.max > range.min ? ((range.value - range.min) / (range.max - range.min)) * 100 : 0
  const onKeyDown = (event: KeyboardEvent) => {
    const step = rangeStep(range)
    const next: Record<string, number> = {
      ArrowRight: range.value + step,
      ArrowLeft: range.value - step,
      PageUp: range.value + step * 4,
      PageDown: range.value - step * 4,
      Home: range.min,
      End: range.max,
    }
    const value = next[event.key]
    if (value === undefined) return
    event.preventDefault()
    event.stopPropagation()
    if (!node.disabled) act(node.id, "setProgress", { value: clampRange(range, value) })
  }
  const slider = (
    <div
      ref={ref}
      role="slider"
      tabIndex={-1}
      data-node-id={node.id}
      data-origin={node.origin}
      aria-label={name}
      aria-valuemin={range.min}
      aria-valuemax={range.max}
      aria-valuenow={range.value}
      aria-valuetext={range.text}
      aria-disabled={node.disabled || undefined}
      aria-description={description(node, labels, false)}
      style={rectStyle(node, project, layout)}
      className={
        layout === "overlay"
          ? overlayLeaf
          : "relative h-2 w-48 max-w-full rounded-full border border-control bg-muted outline-hidden focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-primary"
      }
      onKeyDown={onKeyDown}
    >
      {layout === "text" && (
        <span
          aria-hidden
          className="absolute inset-y-0 start-0 rounded-full bg-primary"
          style={{ width: `${share}%` }}
        />
      )}
    </div>
  )
  if (layout === "overlay") return slider
  return (
    <div className="grid min-w-0 gap-1">
      <span aria-hidden className="flex min-w-0 flex-wrap items-center gap-2 text-sm">
        <span className="min-w-0 [overflow-wrap:anywhere]" dir="auto">
          {name}
        </span>
        <span className="text-muted-foreground tabular-nums">{range.text ?? range.value}</span>
        <OriginMark node={node} />
      </span>
      {slider}
    </div>
  )
}

function TextboxLeaf({ node }: LeafProps) {
  const { layout, project, labels, act, idPrefix } = useMirror()
  const ref = useRegister(node.id)
  const [draft, setDraft] = useState<string | null>(null)
  const name = foldedText(node) || node.placeholder || labels.unlabelled
  const shown = node.password ? "" : (node.value ?? "")
  const value = draft ?? shown
  const errorId = node.invalid && node.error ? domId(idPrefix, node.id, "error") : undefined
  const send = () => {
    if (draft !== null && draft !== shown) act(node.id, "setText", { text: draft })
  }
  const common = {
    "data-node-id": node.id,
    "data-origin": node.origin,
    tabIndex: -1,
    value,
    placeholder: layout === "text" ? node.placeholder : undefined,
    "aria-label": name,
    "aria-required": node.required || undefined,
    "aria-invalid": node.invalid || undefined,
    "aria-errormessage": errorId,
    "aria-describedby": errorId,
    "aria-description": description(node, labels, false),
    readOnly: node.disabled,
    "aria-disabled": node.disabled || undefined,
    style: rectStyle(node, project, layout),
    className:
      layout === "overlay"
        ? cn(overlayLeaf, "resize-none caret-primary")
        : "min-h-8 w-full min-w-0 rounded-md-plus border border-control bg-surface px-2.5 py-1 text-sm text-foreground outline-hidden placeholder:text-muted-foreground focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-primary aria-invalid:border-danger",
    onChange: (event: { target: { value: string } }) => setDraft(event.target.value),
    onBlur: () => {
      send()
      setDraft(null)
    },
    onKeyDown: (event: KeyboardEvent) => {
      if (event.key !== "Enter" || event.nativeEvent.isComposing) return
      if (node.multiLine && !(event.ctrlKey || event.metaKey)) return
      event.preventDefault()
      send()
      setDraft(null)
      act(node.id, "commit")
    },
  }
  const field = node.multiLine ? (
    <textarea ref={ref} rows={3} {...common} />
  ) : (
    <input ref={ref} type={node.password ? "password" : "text"} {...common} />
  )
  const error = errorId ? (
    <span
      id={errorId}
      className={layout === "overlay" ? "sr-only" : "text-xs text-danger [overflow-wrap:anywhere]"}
      dir="auto"
    >
      {node.error}
    </span>
  ) : null
  if (layout === "overlay") {
    return (
      <>
        {field}
        {error}
      </>
    )
  }
  return (
    <div className="grid w-80 max-w-full min-w-0 gap-1">
      <span aria-hidden className="flex min-w-0 flex-wrap items-center gap-2 text-sm font-medium">
        <span className="min-w-0 [overflow-wrap:anywhere]" dir="auto">
          {name}
        </span>
        <OriginMark node={node} />
      </span>
      {field}
      {error}
    </div>
  )
}

function ReadLeaf({ node }: LeafProps) {
  const { layout, project, labels } = useMirror()
  const ref = useRegister(node.id)
  const name = foldedText(node)
  const style = rectStyle(node, project, layout)
  const base = {
    "data-node-id": node.id,
    "data-origin": node.origin,
    tabIndex: -1,
    "aria-description": description(node, labels, false),
    style,
  }
  const overlay = layout === "overlay"
  if (node.role === "heading") {
    return (
      <div
        ref={ref}
        role="heading"
        aria-level={node.level ?? 3}
        {...base}
        className={overlay ? overlayLeaf : "min-w-0 text-base font-semibold [overflow-wrap:anywhere]"}
        dir="auto"
      >
        {name}
        <OriginMark node={node} />
      </div>
    )
  }
  if (node.role === "image") {
    return (
      <span
        ref={ref}
        role="img"
        aria-label={name}
        {...base}
        className={
          overlay ? overlayLeaf : "inline-flex min-w-0 items-center gap-2 text-sm text-muted-foreground italic"
        }
      >
        {!overlay && (
          <span aria-hidden className="min-w-0 [overflow-wrap:anywhere]" dir="auto">
            {labels.image}: {name}
          </span>
        )}
        <OriginMark node={node} />
      </span>
    )
  }
  if (node.role === "progressbar") {
    const range = node.range ?? { min: 0, max: 100, value: 0 }
    const share = range.max > range.min ? ((range.value - range.min) / (range.max - range.min)) * 100 : 0
    return (
      <div
        ref={ref}
        role="progressbar"
        aria-label={name || undefined}
        aria-valuemin={range.min}
        aria-valuemax={range.max}
        aria-valuenow={range.value}
        aria-valuetext={range.text}
        {...base}
        className={overlay ? overlayLeaf : "relative h-2 w-48 max-w-full overflow-hidden rounded-full bg-muted"}
      >
        {!overlay && (
          <span aria-hidden className="absolute inset-y-0 start-0 bg-primary" style={{ width: `${share}%` }} />
        )}
      </div>
    )
  }
  return (
    <p
      ref={ref}
      {...base}
      className={overlay ? overlayLeaf : "min-w-0 text-sm whitespace-pre-line [overflow-wrap:anywhere]"}
      dir="auto"
    >
      {name}
      <OriginMark node={node} />
    </p>
  )
}

function Leaf(props: LeafProps) {
  switch (props.node.role) {
    case "slider":
      return <SliderLeaf {...props} />
    case "textbox":
      return <TextboxLeaf {...props} />
    case "heading":
    case "text":
    case "image":
    case "progressbar":
      return <ReadLeaf {...props} />
    default:
      return <ButtonLeaf {...props} />
  }
}

function Nodes({ nodes, parent }: { nodes: readonly MirrorNode[]; parent?: "list" | "tablist" }) {
  const { layout } = useMirror()
  return nodes.map((node) =>
    parent === "list" && node.role !== "listitem" ? (
      <li key={node.id} className={layout === "overlay" ? undefined : "min-w-0"}>
        <MirrorNodeView node={node} />
      </li>
    ) : (
      <MirrorNodeView key={node.id} node={node} parent={parent} />
    ),
  )
}

const MirrorNodeView = memo(
  function MirrorNodeView({ node, parent }: LeafProps): ReactNode {
    const { layout, idPrefix } = useMirror()
    const overlay = layout === "overlay"
    const children = node.children ?? []
    if (isLeaf(node)) return <Leaf node={node} parent={parent} />
    const name = node.name?.trim()
    if (node.role === "list") {
      return (
        <ul
          role="list"
          aria-label={name || undefined}
          data-node-group={node.id}
          className={overlay ? undefined : "grid min-w-0 gap-1.5"}
        >
          <Nodes nodes={children} parent="list" />
        </ul>
      )
    }
    if (node.role === "listitem") {
      const content = (
        <div className={overlay ? undefined : "grid min-w-0 justify-items-start gap-1.5"}>
          <Nodes nodes={children} />
        </div>
      )
      if (parent !== "list") return content
      return (
        <li
          aria-setsize={node.setSize}
          aria-posinset={node.posInSet}
          className={overlay ? undefined : "min-w-0 rounded-md border border-border px-2.5 py-2"}
        >
          {content}
        </li>
      )
    }
    if (node.role === "tablist") {
      return (
        <div
          role="tablist"
          aria-label={name || undefined}
          className={overlay ? undefined : "flex min-w-0 flex-wrap gap-1.5"}
        >
          <Nodes nodes={children} parent="tablist" />
        </div>
      )
    }
    if (node.role === "pane" && name) {
      const headingId = domId(idPrefix, node.id, "pane")
      return (
        <section aria-labelledby={headingId} className={overlay ? undefined : "grid min-w-0 justify-items-start gap-2"}>
          <h2 id={headingId} className={overlay ? "sr-only" : "text-base font-semibold"} dir="auto">
            {name}
          </h2>
          <Nodes nodes={children} />
        </section>
      )
    }
    return (
      <div
        role={name ? "group" : undefined}
        aria-label={name || undefined}
        className={overlay ? undefined : "grid min-w-0 justify-items-start gap-2"}
      >
        <Nodes nodes={children} />
      </div>
    )
  },
  (a, b) => a.parent === b.parent && sameNode(a.node, b.node),
)

const WindowView = memo(
  function WindowView({ window, first }: { window: MirrorWindow; first: boolean }) {
    const { layout, labels, idPrefix } = useMirror()
    const overlay = layout === "overlay"
    const headingId = domId(idPrefix, window.id, "window")
    const title = labels.window(window.app ?? "", window.title ?? "") || labels.windowKinds[window.kind]
    const Heading = window.kind === "app" && first ? "h1" : "h2"
    return (
      <section
        role={window.kind === "dialog" ? "dialog" : undefined}
        aria-labelledby={headingId}
        data-window-kind={window.kind}
        className={overlay ? "border-0" : "grid min-w-0 justify-items-start gap-2.5"}
      >
        <Heading
          id={headingId}
          className={overlay ? "sr-only" : cn("min-w-0 font-semibold", Heading === "h1" ? "text-lg" : "text-base")}
          dir="auto"
        >
          {title}
        </Heading>
        <Nodes nodes={window.nodes} />
      </section>
    )
  },
  (a, b) => a.first === b.first && a.window.id === b.window.id && sameWindow(a.window, b.window),
)

function sameWindow(a: MirrorWindow, b: MirrorWindow): boolean {
  if (a === b) return true
  if (a.kind !== b.kind || a.app !== b.app || a.title !== b.title || a.nodes.length !== b.nodes.length) return false
  return a.nodes.every((node, index) => sameNode(node, b.nodes[index] as MirrorNode))
}

const moves: Record<string, CursorMove> = { ArrowDown: "next", ArrowUp: "previous", Home: "first", End: "last" }

function DeviceA11yMirror({
  windows,
  layout = "text",
  project,
  focusId,
  paused = false,
  pausedApp,
  truncated = false,
  onAct,
  onFocus,
  onNeedMore,
  onFixLabel,
  labels,
  className,
  onKeyDown,
  ...props
}: DeviceA11yMirrorProps) {
  const l = useMemo(() => ({ ...deviceA11yMirrorLabels, ...labels }), [labels])
  const idPrefix = useId().replace(/:/g, "")
  const rootRef = useRef<HTMLElement>(null)
  const elements = useRef(new Map<string, HTMLElement>())
  const active = useRef<string | null>(null)
  const lastIndex = useRef(0)
  const focused = useRef<HTMLElement | null>(null)
  const callbacks = useRef({ onAct, onFocus, onNeedMore, onFixLabel })
  useLayoutEffect(() => {
    callbacks.current = { onAct, onFocus, onNeedMore, onFixLabel }
  })
  const [menuId, setMenuId] = useState<string | null>(null)
  const stops = useMemo(() => cursorStops(paused ? [] : windows), [windows, paused])
  const order = useMemo(() => new Map(stops.map((stop, index) => [stop.id, index])), [stops])

  const setActive = useCallback((id: string | null) => {
    const previous = active.current ? elements.current.get(active.current) : undefined
    if (previous && active.current !== id) previous.tabIndex = -1
    active.current = id
    const element = id ? elements.current.get(id) : undefined
    if (element) element.tabIndex = 0
  }, [])

  const register = useCallback((id: string, element: HTMLElement) => {
    elements.current.set(id, element)
    element.tabIndex = active.current === id ? 0 : -1
  }, [])

  const unregister = useCallback((id: string, element: HTMLElement) => {
    if (elements.current.get(id) === element) elements.current.delete(id)
  }, [])

  const act = useCallback(
    (id: string, action: MirrorAction, args?: MirrorActArgs) => callbacks.current.onAct(id, action, args),
    [],
  )

  const context = useMemo<MirrorContextValue>(
    () => ({ layout, project, labels: l, idPrefix, act, register, unregister }),
    [layout, project, l, idPrefix, act, register, unregister],
  )

  useLayoutEffect(() => {
    const lost = focused.current !== null && !focused.current.isConnected
    if (active.current && order.has(active.current) && elements.current.has(active.current)) {
      setActive(active.current)
      return
    }
    const fallback = stops[Math.min(lastIndex.current, stops.length - 1)]
    setActive(fallback?.id ?? null)
    if (lost && fallback && (document.activeElement === null || document.activeElement === document.body)) {
      elements.current.get(fallback.id)?.focus()
    }
  }, [stops, order, setActive])

  useEffect(() => {
    if (!focusId || !order.has(focusId)) return
    const element = elements.current.get(focusId)
    if (!element) return
    const current = document.activeElement
    const holding = current instanceof HTMLInputElement || current instanceof HTMLTextAreaElement
    const inside = rootRef.current?.contains(current) ?? false
    if (inside && holding && current !== element) return
    setActive(focusId)
    if (inside && current !== element) element.focus()
  }, [focusId, order, setActive])

  const focusStop = (index: number) => {
    const stop = stops[index]
    if (!stop) return
    elements.current.get(stop.id)?.focus()
  }

  const handleKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    onKeyDown?.(event)
    if (event.defaultPrevented) return
    const target = (event.target as HTMLElement).closest<HTMLElement>("[data-node-id]")
    const id = target?.dataset.nodeId
    if (!target || !id) return
    if ((event.key === "F10" && event.shiftKey) || event.key === "ContextMenu") {
      event.preventDefault()
      const rect = target.getBoundingClientRect()
      target.dispatchEvent(
        new MouseEvent("contextmenu", {
          bubbles: true,
          cancelable: true,
          clientX: rect.left + rect.width / 2,
          clientY: rect.top + rect.height / 2,
        }),
      )
      return
    }
    const move = moves[event.key]
    if (!move || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return
    if (target instanceof HTMLTextAreaElement) return
    if (target instanceof HTMLInputElement && (move === "first" || move === "last")) return
    const index = order.get(id)
    if (index === undefined) return
    event.preventDefault()
    const result = moveCursor(stops, index, move)
    if (!result) return
    if (result.kind === "more") callbacks.current.onNeedMore?.(result.direction, result.scroller)
    else focusStop(result.index)
  }

  const handleFocus = (event: { target: EventTarget }) => {
    const target = (event.target as HTMLElement).closest<HTMLElement>("[data-node-id]")
    const id = target?.dataset.nodeId
    if (!target || !id) return
    focused.current = target
    lastIndex.current = order.get(id) ?? lastIndex.current
    setActive(id)
    callbacks.current.onFocus?.(id)
  }

  const handleContextMenu = (event: ReactMouseEvent<HTMLElement>) => {
    const target = (event.target as HTMLElement).closest<HTMLElement>("[data-node-id]")
    const id = target?.dataset.nodeId
    const node = id ? findNode(windows, id) : undefined
    const items = node ? menuItemsOf(node) : undefined
    const fix = Boolean(onFixLabel && node && (isActionable(node) || node.role === "image"))
    if (!node || !items || (items.actions.length === 0 && items.custom.length === 0 && !fix)) {
      event.preventDefault()
      return
    }
    setMenuId(node.id)
  }

  const menuNode = menuId ? findNode(windows, menuId) : undefined
  const menu = menuNode ? menuItemsOf(menuNode) : undefined
  const menuName = menuNode ? foldedText(menuNode) : ""

  const overlay = layout === "overlay"
  let body: ReactNode
  if (paused) {
    body = (
      <p role="status" className={overlay ? "sr-only" : "text-sm text-muted-foreground"}>
        {l.paused(pausedApp ?? "")}
      </p>
    )
  } else if (windows.length === 0) {
    body = <p className={overlay ? "sr-only" : "text-sm text-muted-foreground"}>{l.empty}</p>
  } else {
    body = (
      <>
        {windows.map((window, index) => (
          <WindowView key={window.id} window={window} first={index === 0} />
        ))}
        {truncated && <p className={overlay ? "sr-only" : "text-xs text-muted-foreground"}>{l.truncated}</p>}
      </>
    )
  }

  return (
    <MirrorContext value={context}>
      <ContextMenuPrimitive.Root onOpenChange={(open) => !open && setMenuId(null)}>
        <ContextMenuPrimitive.Trigger asChild>
          <section
            ref={rootRef}
            data-slot="device-a11y-mirror"
            data-layout={layout}
            aria-label={l.label}
            className={cn(
              overlay
                ? "absolute inset-0 overflow-hidden forced-color-adjust-none"
                : "grid min-w-0 content-start justify-items-start gap-4 text-sm text-foreground",
              className,
            )}
            onKeyDown={handleKeyDown}
            onFocus={handleFocus}
            onContextMenuCapture={handleContextMenu}
            {...props}
          >
            {body}
          </section>
        </ContextMenuPrimitive.Trigger>
        {menuNode && menu && (
          <ContextMenuContent data-slot="device-a11y-mirror-menu" aria-label={l.menu(menuName)}>
            {menu.actions.map((action) => (
              <ContextMenuItem key={action} onSelect={() => act(menuNode.id, action)}>
                {l.actions[action]}
              </ContextMenuItem>
            ))}
            {menu.custom.map((custom) => (
              <ContextMenuItem key={custom.id} onSelect={() => act(menuNode.id, "custom", { customId: custom.id })}>
                {custom.label}
              </ContextMenuItem>
            ))}
            {onFixLabel && (isActionable(menuNode) || menuNode.role === "image") && (
              <>
                {(menu.actions.length > 0 || menu.custom.length > 0) && <ContextMenuSeparator />}
                <ContextMenuItem onSelect={() => callbacks.current.onFixLabel?.(menuNode.id)}>
                  {l.fixLabel}
                </ContextMenuItem>
              </>
            )}
          </ContextMenuContent>
        )}
      </ContextMenuPrimitive.Root>
    </MirrorContext>
  )
}

export { DeviceA11yMirror }
