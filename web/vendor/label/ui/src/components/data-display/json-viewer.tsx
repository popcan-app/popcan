import { ChevronRight } from "lucide-react"
import { useMemo, useState, type ComponentProps, type KeyboardEvent } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import {
  isBranch,
  pathsToDepth,
  resolveFocusPath,
  toJsonTree,
  type JsonBranchNode,
  type JsonNode,
  type JsonScalarNode,
} from "./json-tree"

export interface JsonViewerLabels {
  showMoreLabel: (count: number) => string
  omittedLabel: (count: number) => string
}

export const jsonViewerLabels: JsonViewerLabels = {
  showMoreLabel: (count) => `Show ${count} more`,
  omittedLabel: (count) => (count === 1 ? "1 more item not shown" : `${count} more items not shown`),
}

export interface JsonViewerProps extends Omit<ComponentProps<"div">, "children"> {
  value: unknown
  label: string
  defaultExpandDepth?: number
  expanded?: readonly string[]
  onExpandedChange?: (paths: readonly string[]) => void
  maxDepth?: number
  maxChildren?: number
  maxNodes?: number
  maxString?: number
  pageSize?: number
  showMoreLabel?: (count: number) => string
  omittedLabel?: (count: number) => string
}

const scalarTone = {
  string: "text-ok",
  number: "text-primary",
  boolean: "text-agent",
  null: "text-muted-foreground italic",
  unsupported: "text-muted-foreground italic",
} as const

function Key({ name, array }: { name: string | null; array: boolean }) {
  if (name === null) return null
  return (
    <span className="text-muted-foreground">
      {array ? (
        <span className="tabular-nums">{name}</span>
      ) : (
        <bdi className="text-foreground">{JSON.stringify(name)}</bdi>
      )}
      :{" "}
    </span>
  )
}

const rowClass =
  "flex min-h-6 min-w-0 items-center rounded-xs text-start [[role=treeitem]:focus-visible>&]:outline-2 [[role=treeitem]:focus-visible>&]:outline-ring"

interface TreeState {
  open: ReadonlySet<string>
  focusPath: string
  toggle: (path: string) => void
  visible: (path: string) => number
  more: (path: string) => void
  focus: (path: string) => void
  step: number
  showMoreLabel: (count: number) => string
  omittedLabel: (count: number) => string
}

interface ItemPosition {
  level: number
  setSize: number
  posInSet: number
}

function Scalar({
  node,
  array,
  state,
  position,
}: {
  node: JsonScalarNode
  array: boolean
  state: TreeState
  position: ItemPosition
}) {
  return (
    <li
      data-slot="json-viewer-value"
      data-path={node.path}
      role="treeitem"
      aria-level={position.level}
      aria-setsize={position.setSize}
      aria-posinset={position.posInSet}
      tabIndex={state.focusPath === node.path ? 0 : -1}
      className="min-w-0 outline-hidden"
    >
      <span className={cn(rowClass, "block ps-5 [overflow-wrap:anywhere]")}>
        <Key name={node.key} array={array} />
        <span className={scalarTone[node.kind]}>
          {node.kind === "string" ? (
            <bdi>
              {JSON.stringify(node.text)}
              {node.clipped && "…"}
            </bdi>
          ) : (
            node.text
          )}
        </span>
      </span>
    </li>
  )
}

function Branch({
  node,
  array,
  state,
  position,
}: {
  node: JsonBranchNode
  array: boolean
  state: TreeState
  position: ItemPosition
}) {
  const expandable = !node.tooDeep && node.size > 0
  const isOpen = expandable && state.open.has(node.path)
  const [openMark, closeMark] = node.kind === "array" ? ["[", "]"] : ["{", "}"]
  const limit = state.visible(node.path)
  const children = node.children.slice(0, limit)
  const pending = node.children.length - children.length
  const omittedNote = pending === 0 && node.omitted > 0
  const childCount = children.length + (pending > 0 || omittedNote ? 1 : 0)
  const childLevel = position.level + 1
  return (
    <li
      data-slot="json-viewer-branch"
      data-path={node.path}
      role="treeitem"
      aria-level={position.level}
      aria-setsize={position.setSize}
      aria-posinset={position.posInSet}
      aria-expanded={expandable ? isOpen : undefined}
      aria-disabled={expandable ? undefined : true}
      tabIndex={state.focusPath === node.path ? 0 : -1}
      className="grid min-w-0 outline-hidden"
    >
      <span
        data-slot="json-viewer-toggle"
        onClick={(event) => {
          event.stopPropagation()
          if (expandable) state.toggle(node.path)
        }}
        className={cn(rowClass, expandable && "hover:bg-hover")}
      >
        <ChevronRight
          aria-hidden
          className={cn(
            "size-4 shrink-0 text-muted-foreground rtl:-scale-x-100",
            isOpen && "rotate-90 rtl:-rotate-90",
            !expandable && "invisible",
          )}
        />
        <span className="ms-1 min-w-0 [overflow-wrap:anywhere]">
          <Key name={node.key} array={array} />
          <span className="text-muted-foreground">
            {openMark}
            {!isOpen && (
              <>
                {node.size > 0 && "…"}
                {closeMark}
                <span className="ms-1.5 text-2xs tabular-nums">{node.size}</span>
              </>
            )}
          </span>
        </span>
      </span>
      {isOpen && (
        <>
          <ul role="group" className="ms-2 grid min-w-0 border-s border-border ps-2">
            {children.map((child, index) => (
              <JsonTreeNode
                key={child.path}
                node={child}
                array={node.kind === "array"}
                state={state}
                position={{ level: childLevel, setSize: childCount, posInSet: index + 1 }}
              />
            ))}
            {pending > 0 && (
              <li
                data-slot="json-viewer-more"
                data-path={`${node.path}#more`}
                data-action="more"
                role="treeitem"
                aria-level={childLevel}
                aria-setsize={childCount}
                aria-posinset={childCount}
                tabIndex={state.focusPath === `${node.path}#more` ? 0 : -1}
                onClick={(event) => {
                  event.stopPropagation()
                  state.more(node.path)
                  if (pending <= state.step) {
                    state.focus(node.path)
                    event.currentTarget.closest<HTMLElement>('[role="treeitem"][aria-expanded]')?.focus()
                  }
                }}
                className="min-w-0 ps-5 outline-hidden"
              >
                <span className={cn(rowClass, "inline-flex px-1 font-sans text-xs text-primary hover:bg-hover")}>
                  {state.showMoreLabel(pending)}
                </span>
              </li>
            )}
            {omittedNote && (
              <li
                data-slot="json-viewer-omitted"
                data-path={`${node.path}#omitted`}
                role="treeitem"
                aria-level={childLevel}
                aria-setsize={childCount}
                aria-posinset={childCount}
                aria-disabled
                tabIndex={state.focusPath === `${node.path}#omitted` ? 0 : -1}
                className="min-w-0 ps-5 font-sans text-xs text-muted-foreground tabular-nums outline-hidden"
              >
                <span className={rowClass}>{state.omittedLabel(node.omitted)}</span>
              </li>
            )}
          </ul>
          <span aria-hidden className="ps-5 text-muted-foreground">
            {closeMark}
          </span>
        </>
      )}
    </li>
  )
}

function JsonTreeNode({
  node,
  array,
  state,
  position,
}: {
  node: JsonNode
  array: boolean
  state: TreeState
  position: ItemPosition
}) {
  if (isBranch(node)) return <Branch node={node} array={array} state={state} position={position} />
  return <Scalar node={node} array={array} state={state} position={position} />
}

export type TreeKeyAction =
  | { kind: "focus"; index: number }
  | { kind: "expand" }
  | { kind: "collapse" }
  | { kind: "activate" }

export interface TreeKeyItem {
  level: number
  expanded?: boolean
}

export function treeKeyAction(items: readonly TreeKeyItem[], index: number, key: string): TreeKeyAction | null {
  const item = items[index]
  if (!item) return null
  const last = items.length - 1
  switch (key) {
    case "ArrowDown":
      return index < last ? { kind: "focus", index: index + 1 } : null
    case "ArrowUp":
      return index > 0 ? { kind: "focus", index: index - 1 } : null
    case "Home":
      return { kind: "focus", index: 0 }
    case "End":
      return { kind: "focus", index: last }
    case "ArrowRight":
      if (item.expanded === false) return { kind: "expand" }
      if (item.expanded === true && items[index + 1] && (items[index + 1]?.level ?? 0) > item.level) {
        return { kind: "focus", index: index + 1 }
      }
      return null
    case "ArrowLeft": {
      if (item.expanded === true) return { kind: "collapse" }
      for (let at = index - 1; at >= 0; at -= 1) {
        if ((items[at]?.level ?? 0) < item.level) return { kind: "focus", index: at }
      }
      return null
    }
    case "Enter":
    case " ":
      return { kind: "activate" }
    default:
      return null
  }
}

function JsonViewer({
  value,
  label,
  defaultExpandDepth = 1,
  expanded,
  onExpandedChange,
  maxDepth,
  maxChildren,
  maxNodes,
  maxString,
  pageSize = 50,
  showMoreLabel = jsonViewerLabels.showMoreLabel,
  omittedLabel = jsonViewerLabels.omittedLabel,
  className,
  onKeyDown,
  ...props
}: JsonViewerProps) {
  const tree = useMemo(
    () => toJsonTree(value, { maxDepth, maxChildren, maxNodes, maxString }),
    [value, maxDepth, maxChildren, maxNodes, maxString],
  )
  const initial = useMemo(() => pathsToDepth(tree, defaultExpandDepth), [tree, defaultExpandDepth])
  const [paths, setPaths] = useControllable<readonly string[]>(expanded, initial, onExpandedChange)
  const [pages, setPages] = useState<Readonly<Record<string, number>>>({})
  const step = Math.max(1, Math.floor(Number.isFinite(pageSize) ? pageSize : 1))
  const open = useMemo(() => new Set(paths), [paths])

  const [focused, setFocused] = useState<string | null>(null)

  const toggle = (path: string) => setPaths(open.has(path) ? paths.filter((other) => other !== path) : [...paths, path])

  const visible = (path: string) => (pages[path] ?? 1) * step

  const state: TreeState = {
    open,
    focusPath: focused === null ? tree.path : resolveFocusPath(tree, focused, open, visible),
    toggle,
    visible,
    more: (path) => setPages({ ...pages, [path]: (pages[path] ?? 1) + 1 }),
    focus: setFocused,
    step,
    showMoreLabel,
    omittedLabel,
  }

  const navigate = (event: KeyboardEvent<HTMLDivElement>) => {
    onKeyDown?.(event)
    if (event.defaultPrevented || event.altKey || event.ctrlKey || event.metaKey) return
    if (!(event.target instanceof HTMLElement) || event.target.getAttribute("role") !== "treeitem") return
    const items = [...event.currentTarget.querySelectorAll<HTMLElement>('[role="treeitem"]')]
    const index = items.indexOf(event.target)
    const action = treeKeyAction(
      items.map((item) => ({
        level: Number(item.getAttribute("aria-level")) || 1,
        expanded: item.hasAttribute("aria-expanded") ? item.getAttribute("aria-expanded") === "true" : undefined,
      })),
      index,
      event.key,
    )
    if (!action) return
    event.preventDefault()
    const path = event.target.dataset.path
    if (action.kind === "focus") {
      const next = items[action.index]
      if (!next) return
      setFocused(next.dataset.path ?? null)
      next.focus()
      next.scrollIntoView({ block: "nearest" })
      return
    }
    if (!path) return
    if (action.kind === "expand" || action.kind === "collapse") {
      toggle(path)
      return
    }
    if (event.target.dataset.action === "more") {
      const branch = path.slice(0, -"#more".length)
      state.more(branch)
      setFocused(branch)
      event.target.closest<HTMLElement>('[role="treeitem"][aria-expanded]')?.focus()
      return
    }
    if (event.target.hasAttribute("aria-expanded")) toggle(path)
  }

  return (
    <div
      data-slot="json-viewer"
      dir="ltr"
      onKeyDown={navigate}
      onFocus={(event) => {
        const path = event.target instanceof HTMLElement ? event.target.dataset.path : undefined
        if (path && path !== focused && event.target.getAttribute("role") === "treeitem") setFocused(path)
      }}
      className={cn("min-w-0 overflow-auto font-mono text-xs/5 [scrollbar-width:thin]", className)}
      {...props}
    >
      <ul role="tree" aria-label={label} className="grid min-w-0">
        <JsonTreeNode node={tree} array={false} state={state} position={{ level: 1, setSize: 1, posInSet: 1 }} />
      </ul>
    </div>
  )
}

export { JsonViewer }
