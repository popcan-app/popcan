export type FolderNameProblem = "empty" | "invalid" | "tooLong" | "exists"

export const maxFolderNameLength = 255

const reserved = new Set(["/", "\\", ":", "*", "?", '"', "<", ">", "|"])

function hasBadChar(name: string): boolean {
  for (const char of name) {
    const code = char.codePointAt(0) ?? 0
    if (code < 0x20 || code === 0x7f || reserved.has(char)) return true
    if (
      (code >= 0x200e && code <= 0x200f) ||
      (code >= 0x202a && code <= 0x202e) ||
      (code >= 0x2066 && code <= 0x2069)
    ) {
      return true
    }
  }
  return false
}

export function folderNameKey(name: string): string {
  return name.trim().toLowerCase()
}

export function checkFolderName(name: string, existing: readonly string[] = []): FolderNameProblem | null {
  const trimmed = name.trim()
  if (trimmed === "") return "empty"
  if (trimmed.length > maxFolderNameLength) return "tooLong"
  if (trimmed === "." || trimmed === ".." || trimmed.endsWith(".") || hasBadChar(trimmed)) return "invalid"
  const key = folderNameKey(trimmed)
  if (existing.some((other) => folderNameKey(other) === key)) return "exists"
  return null
}
