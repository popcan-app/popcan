export type GitFileStatus = "added" | "modified" | "deleted" | "renamed" | "untracked"

export const gitStatusLetters: Record<GitFileStatus, string> = {
  added: "A",
  modified: "M",
  deleted: "D",
  renamed: "R",
  untracked: "U",
}

export const gitStatusLabels: Record<GitFileStatus, string> = {
  added: "Added",
  modified: "Modified",
  deleted: "Deleted",
  renamed: "Renamed",
  untracked: "Untracked",
}

function pad(value: number): string {
  return String(value).padStart(2, "0")
}

export function formatRunDuration(ms: number | null | undefined): string {
  if (ms === null || ms === undefined || !Number.isFinite(ms) || ms < 0) return "—"
  const total = Math.floor(ms / 1000)
  if (total < 1) return ms < 1 ? "0s" : "<1s"
  const hours = Math.floor(total / 3600)
  const minutes = Math.floor((total % 3600) / 60)
  const seconds = total % 60
  if (hours > 0) return `${hours}h ${pad(minutes)}m`
  if (minutes > 0) return `${minutes}m ${pad(seconds)}s`
  return `${seconds}s`
}

export function shortCommitHash(hash: string, length = 7): string {
  const size = Number.isFinite(length) ? Math.max(4, Math.min(40, Math.floor(length))) : 7
  let out = ""
  for (const char of hash.trim()) {
    if (out.length >= size) break
    if (/^[0-9a-fA-F]$/.test(char)) out += char.toLowerCase()
    else break
  }
  return out || "—"
}

export function baseName(path: string): string {
  const trimmed = path.endsWith("/") ? path.slice(0, -1) : path
  const at = trimmed.lastIndexOf("/")
  return at === -1 ? trimmed : trimmed.slice(at + 1)
}

export function fileExtension(name: string): string {
  const base = baseName(name)
  const at = base.lastIndexOf(".")
  if (at <= 0 || at === base.length - 1) return ""
  return base.slice(at + 1, at + 9).toLowerCase()
}

export function keepLast<T>(items: readonly T[], max: number): { shown: T[]; hidden: number } {
  const cap = Number.isFinite(max) ? Math.max(0, Math.floor(max)) : 0
  if (items.length <= cap) return { shown: [...items], hidden: 0 }
  return { shown: items.slice(items.length - cap), hidden: items.length - cap }
}

export function keepFirst<T>(items: readonly T[], max: number): { shown: T[]; hidden: number } {
  const cap = Number.isFinite(max) ? Math.max(0, Math.floor(max)) : 0
  if (items.length <= cap) return { shown: [...items], hidden: 0 }
  return { shown: items.slice(0, cap), hidden: items.length - cap }
}

function safeCount(value: number): number {
  return Number.isFinite(value) && value > 0 ? Math.floor(value) : 0
}

export function aheadBehindText(ahead: number, behind: number): string {
  const parts: string[] = []
  if (safeCount(ahead) > 0) parts.push(`${safeCount(ahead)} ahead`)
  if (safeCount(behind) > 0) parts.push(`${safeCount(behind)} behind`)
  return parts.length > 0 ? parts.join(", ") : "up to date"
}
