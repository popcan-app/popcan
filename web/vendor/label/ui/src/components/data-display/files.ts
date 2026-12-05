export interface FileLike {
  name: string
  type: string
  size: number
}

export type RejectReason = "type" | "size" | "count"

export interface Rejection<F extends FileLike = FileLike> {
  file: F
  reason: RejectReason
}

export interface FileCheck<F extends FileLike = FileLike> {
  accepted: F[]
  rejected: Rejection<F>[]
}

export interface FileRules {
  accept?: string
  maxSize?: number
  maxFiles?: number
}

const maxAcceptTokens = 64

export function parseAccept(accept: string | undefined): string[] {
  if (!accept) return []
  const tokens: string[] = []
  for (const raw of accept.split(",")) {
    const token = raw.trim().toLowerCase()
    if (token) tokens.push(token)
    if (tokens.length >= maxAcceptTokens) break
  }
  return tokens
}

export function matchesAccept(file: Pick<FileLike, "name" | "type">, tokens: readonly string[]): boolean {
  if (tokens.length === 0) return true
  const name = file.name.toLowerCase()
  const type = file.type.toLowerCase()
  return tokens.some((token) => {
    if (token === "*" || token === "*/*") return true
    if (token.startsWith(".")) return name.length > token.length && name.endsWith(token)
    if (token.endsWith("/*")) return type.startsWith(token.slice(0, -1))
    return type === token
  })
}

export function checkFiles<F extends FileLike>(files: readonly F[], rules: FileRules = {}): FileCheck<F> {
  const tokens = parseAccept(rules.accept)
  const maxSize = rules.maxSize !== undefined && Number.isFinite(rules.maxSize) ? rules.maxSize : Infinity
  const maxFiles =
    rules.maxFiles !== undefined && Number.isFinite(rules.maxFiles) ? Math.max(0, Math.floor(rules.maxFiles)) : Infinity
  const accepted: F[] = []
  const rejected: Rejection<F>[] = []
  for (const file of files) {
    if (!matchesAccept(file, tokens)) rejected.push({ file, reason: "type" })
    else if (!(file.size >= 0) || file.size > maxSize) rejected.push({ file, reason: "size" })
    else if (accepted.length >= maxFiles) rejected.push({ file, reason: "count" })
    else accepted.push(file)
  }
  return { accepted, rejected }
}

const units = ["B", "KB", "MB", "GB", "TB"] as const

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return "—"
  let value = bytes
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit += 1
  }
  if (unit > 0 && unit < units.length - 1 && Math.round(value) >= 1024) {
    value /= 1024
    unit += 1
  }
  const shown = unit === 0 || value >= 10 ? String(Math.round(value)) : value.toFixed(1)
  return `${shown.replace(/\.0$/, "")} ${units[unit]}`
}
