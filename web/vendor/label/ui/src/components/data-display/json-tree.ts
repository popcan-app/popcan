export type JsonScalarKind = "string" | "number" | "boolean" | "null" | "unsupported"

interface NodeBase {
  path: string
  key: string | null
}

export interface JsonScalarNode extends NodeBase {
  kind: JsonScalarKind
  text: string
  clipped: boolean
}

export interface JsonBranchNode extends NodeBase {
  kind: "object" | "array"
  size: number
  children: JsonNode[]
  omitted: number
  tooDeep: boolean
}

export type JsonNode = JsonScalarNode | JsonBranchNode

export interface JsonTreeLimits {
  maxDepth?: number
  maxChildren?: number
  maxNodes?: number
  maxString?: number
}

interface Budget {
  nodes: number
}

function limit(value: number | undefined, fallback: number, min: number): number {
  if (value === undefined || !Number.isFinite(value)) return fallback
  return Math.max(min, Math.floor(value))
}

function scalar(
  path: string,
  key: string | null,
  kind: JsonScalarKind,
  text: string,
  maxString: number,
): JsonScalarNode {
  const clipped = text.length > maxString
  return { path, key, kind, text: clipped ? text.slice(0, maxString) : text, clipped }
}

function entriesOf(value: object, max: number): { entries: [string, unknown][]; size: number } {
  if (Array.isArray(value)) {
    const entries: [string, unknown][] = []
    for (let index = 0; index < value.length && index < max; index += 1) entries.push([String(index), value[index]])
    return { entries, size: value.length }
  }
  const keys = Object.keys(value)
  const entries: [string, unknown][] = []
  for (const key of keys.slice(0, max)) {
    let child: unknown
    try {
      child = (value as Record<string, unknown>)[key]
    } catch {
      child = undefined
    }
    entries.push([key, child])
  }
  return { entries, size: keys.length }
}

function isPlain(value: object): boolean {
  if (Array.isArray(value)) return true
  const proto: unknown = Object.getPrototypeOf(value)
  return proto === Object.prototype || proto === null
}

function build(
  value: unknown,
  path: string,
  key: string | null,
  depth: number,
  limits: Required<JsonTreeLimits>,
  budget: Budget,
): JsonNode {
  budget.nodes += 1
  switch (typeof value) {
    case "string":
      return scalar(path, key, "string", value, limits.maxString)
    case "number":
      return scalar(
        path,
        key,
        Number.isFinite(value) ? "number" : "null",
        Number.isFinite(value) ? String(value) : "null",
        limits.maxString,
      )
    case "boolean":
      return scalar(path, key, "boolean", String(value), limits.maxString)
    case "bigint":
      return scalar(path, key, "number", value.toString(), limits.maxString)
    case "object":
      break
    default:
      return scalar(path, key, "unsupported", typeof value, limits.maxString)
  }
  if (value === null) return scalar(path, key, "null", "null", limits.maxString)
  try {
    return branch(value, path, key, depth, limits, budget)
  } catch {
    return scalar(path, key, "unsupported", "object", limits.maxString)
  }
}

function branch(
  value: object,
  path: string,
  key: string | null,
  depth: number,
  limits: Required<JsonTreeLimits>,
  budget: Budget,
): JsonNode {
  if (!isPlain(value)) return scalar(path, key, "unsupported", "object", limits.maxString)
  const kind = Array.isArray(value) ? "array" : "object"
  if (depth >= limits.maxDepth) {
    const size = Array.isArray(value) ? value.length : Object.keys(value).length
    return { path, key, kind, size, children: [], omitted: size, tooDeep: true }
  }
  const room = Math.max(0, Math.min(limits.maxChildren, limits.maxNodes - budget.nodes))
  const { entries, size } = entriesOf(value, room)
  const children: JsonNode[] = []
  for (const [index, [childKey, child]] of entries.entries()) {
    if (budget.nodes >= limits.maxNodes) break
    children.push(build(child, `${path}.${index}`, childKey, depth + 1, limits, budget))
  }
  return { path, key, kind, size, children, omitted: size - children.length, tooDeep: false }
}

export function isBranch(node: JsonNode): node is JsonBranchNode {
  return node.kind === "object" || node.kind === "array"
}

export function toJsonTree(value: unknown, limits: JsonTreeLimits = {}): JsonNode {
  const resolved: Required<JsonTreeLimits> = {
    maxDepth: limit(limits.maxDepth, 12, 0),
    maxChildren: limit(limits.maxChildren, 500, 0),
    maxNodes: limit(limits.maxNodes, 5000, 1),
    maxString: limit(limits.maxString, 2000, 0),
  }
  return build(value, "$", null, 0, resolved, { nodes: 0 })
}

export function pathsToDepth(node: JsonNode, depth: number, out: string[] = []): string[] {
  if (!isBranch(node) || depth <= 0 || node.tooDeep) return out
  out.push(node.path)
  for (const child of node.children) pathsToDepth(child, depth - 1, out)
  return out
}

export function resolveFocusPath(
  node: JsonNode,
  target: string,
  open: ReadonlySet<string>,
  visible: (path: string) => number,
): string {
  if (target === node.path || !isBranch(node)) return node.path
  const expanded = !node.tooDeep && node.size > 0 && open.has(node.path)
  if (!expanded) return node.path
  const shown = node.children.slice(0, Math.max(0, visible(node.path)))
  const pending = node.children.length - shown.length
  if (target === `${node.path}#more`) return pending > 0 ? target : node.path
  if (target === `${node.path}#omitted`) return pending === 0 && node.omitted > 0 ? target : node.path
  const child = shown.find(
    (candidate) =>
      target === candidate.path || target.startsWith(`${candidate.path}.`) || target.startsWith(`${candidate.path}#`),
  )
  return child ? resolveFocusPath(child, target, open, visible) : node.path
}
