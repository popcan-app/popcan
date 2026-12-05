import { ChevronRight } from "lucide-react"
import { useMemo, useState, type ComponentProps } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import {
  isBranch,
  pathsToDepth,
  toJsonTree,
  type JsonBranchNode,
  type JsonNode,
  type JsonScalarNode,
} from "./json-tree"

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

function defaultShowMore(count: number) {
  return `Show ${count} more`
}

function defaultOmitted(count: number) {
  return count === 1 ? "1 more item not shown" : `${count} more items not shown`
}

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

function Scalar({ node, array }: { node: JsonScalarNode; array: boolean }) {
  return (
    <li data-slot="json-viewer-value" className="min-w-0 ps-5 [overflow-wrap:anywhere]">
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
    </li>
  )
}

interface TreeState {
  open: ReadonlySet<string>
  toggle: (path: string) => void
  visible: (path: string) => number
  more: (path: string) => void
  showMoreLabel: (count: number) => string
  omittedLabel: (count: number) => string
}

function Branch({ node, array, state }: { node: JsonBranchNode; array: boolean; state: TreeState }) {
  const expandable = !node.tooDeep && node.size > 0
  const isOpen = expandable && state.open.has(node.path)
  const [openMark, closeMark] = node.kind === "array" ? ["[", "]"] : ["{", "}"]
  const limit = state.visible(node.path)
  const children = node.children.slice(0, limit)
  const pending = node.children.length - children.length
  return (
    <li data-slot="json-viewer-branch" className="grid min-w-0">
      <button
        type="button"
        aria-expanded={expandable ? isOpen : undefined}
        disabled={!expandable}
        onClick={() => state.toggle(node.path)}
        className="flex min-h-6 min-w-0 items-center rounded-xs text-start outline-none not-disabled:hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring"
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
      </button>
      {isOpen && (
        <>
          <ul className="ms-2 grid min-w-0 border-s border-border ps-2">
            {children.map((child) => (
              <JsonTreeNode key={child.path} node={child} array={node.kind === "array"} state={state} />
            ))}
            {pending > 0 && (
              <li className="ps-5">
                <button
                  type="button"
                  data-slot="json-viewer-more"
                  onClick={() => state.more(node.path)}
                  className="min-h-6 rounded-xs px-1 font-sans text-xs text-primary outline-none not-disabled:hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring"
                >
                  {state.showMoreLabel(pending)}
                </button>
              </li>
            )}
            {pending === 0 && node.omitted > 0 && (
              <li className="ps-5 font-sans text-xs text-muted-foreground tabular-nums">
                {state.omittedLabel(node.omitted)}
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

function JsonTreeNode({ node, array, state }: { node: JsonNode; array: boolean; state: TreeState }) {
  if (isBranch(node)) return <Branch node={node} array={array} state={state} />
  return <Scalar node={node} array={array} />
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
  showMoreLabel = defaultShowMore,
  omittedLabel = defaultOmitted,
  className,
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

  const state: TreeState = {
    open,
    toggle: (path) => setPaths(open.has(path) ? paths.filter((other) => other !== path) : [...paths, path]),
    visible: (path) => (pages[path] ?? 1) * step,
    more: (path) => setPages({ ...pages, [path]: (pages[path] ?? 1) + 1 }),
    showMoreLabel,
    omittedLabel,
  }

  return (
    <div
      data-slot="json-viewer"
      role="group"
      aria-label={label}
      dir="ltr"
      className={cn("min-w-0 overflow-auto font-mono text-xs/5 [scrollbar-width:thin]", className)}
      {...props}
    >
      <ul className="grid min-w-0">
        <JsonTreeNode node={tree} array={false} state={state} />
      </ul>
    </div>
  )
}

export { JsonViewer }
