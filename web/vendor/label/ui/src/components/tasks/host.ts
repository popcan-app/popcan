export type HostErrorCode =
  | "empty"
  | "tooLong"
  | "scheme"
  | "path"
  | "port"
  | "userinfo"
  | "characters"
  | "label"
  | "ip"
  | "duplicate"
  | "limit"

export type HostResult = { ok: true; host: string } | { ok: false; code: HostErrorCode }

export const MAX_HOST_LENGTH = 253
const MAX_INPUT_LENGTH = 300

function isLetter(code: number): boolean {
  return code >= 97 && code <= 122
}

function isDigit(code: number): boolean {
  return code >= 48 && code <= 57
}

function trimSpaces(value: string): string {
  let start = 0
  let end = value.length
  while (start < end && value.charCodeAt(start) <= 32) start += 1
  while (end > start && value.charCodeAt(end - 1) <= 32) end -= 1
  return value.slice(start, end)
}

function lowerAscii(value: string): string {
  let out = ""
  for (let i = 0; i < value.length; i += 1) {
    const code = value.charCodeAt(i)
    out += code >= 65 && code <= 90 ? String.fromCharCode(code + 32) : value[i]
  }
  return out
}

export function validateHost(input: string): HostResult {
  if (input.length > MAX_INPUT_LENGTH) return { ok: false, code: "tooLong" }
  const trimmed = trimSpaces(input)
  if (trimmed.length === 0) return { ok: false, code: "empty" }
  if (trimmed.includes("://")) return { ok: false, code: "scheme" }
  if (trimmed.includes("@")) return { ok: false, code: "userinfo" }
  if (trimmed.startsWith("[")) return { ok: false, code: "ip" }
  for (const mark of ["/", "?", "#", "\\"]) {
    if (trimmed.includes(mark)) return { ok: false, code: "path" }
  }
  if (trimmed.includes(":")) return { ok: false, code: "port" }
  let host = lowerAscii(trimmed)
  if (host.endsWith(".")) host = host.slice(0, -1)
  if (host.length === 0) return { ok: false, code: "label" }
  if (host.length > MAX_HOST_LENGTH) return { ok: false, code: "tooLong" }
  for (let i = 0; i < host.length; i += 1) {
    const code = host.charCodeAt(i)
    if (!isLetter(code) && !isDigit(code) && code !== 45 && code !== 46) return { ok: false, code: "characters" }
  }
  const labels = host.split(".")
  for (const label of labels) {
    if (label.length === 0 || label.length > 63) return { ok: false, code: "label" }
    if (label.startsWith("-") || label.endsWith("-")) return { ok: false, code: "label" }
  }
  const last = labels.at(-1) ?? ""
  let numeric = true
  for (let i = 0; i < last.length; i += 1) {
    if (!isDigit(last.charCodeAt(i))) numeric = false
  }
  if (numeric) return { ok: false, code: "ip" }
  return { ok: true, host }
}

export function checkNewHost(input: string, existing: readonly string[], maxHosts: number): HostResult {
  if (existing.length >= maxHosts) return { ok: false, code: "limit" }
  const result = validateHost(input)
  if (!result.ok) return result
  if (existing.includes(result.host)) return { ok: false, code: "duplicate" }
  return result
}

export const defaultHostErrorText: Record<HostErrorCode, string> = {
  empty: "Enter a host name.",
  tooLong: `Use at most ${MAX_HOST_LENGTH} characters.`,
  scheme: "Leave out the scheme: enter example.com, not https://example.com.",
  path: "Enter only the host name, without a path, query or fragment.",
  port: "Leave out the port.",
  userinfo: "Leave out the user name.",
  characters: "Use only letters, digits, hyphens and dots. Write international names in their xn-- form.",
  label: "Each part between dots needs 1 to 63 characters and cannot start or end with a hyphen.",
  ip: "Enter a host name, not an IP address.",
  duplicate: "This host is already on the list.",
  limit: "The list is full. Remove a host first.",
}
