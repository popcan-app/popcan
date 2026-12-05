export type RuleErrorCode =
  | "empty"
  | "tooLong"
  | "scheme"
  | "path"
  | "port"
  | "characters"
  | "label"
  | "wildcard"
  | "address"
  | "duplicate"
  | "limit"

export type RuleCheck = { ok: true; value: string } | { ok: false; code: RuleErrorCode }

export const maxHostnameLength = 253
const maxLabelLength = 63
const maxInputLength = 512

function isLetter(code: number): boolean {
  return code >= 97 && code <= 122
}

function isDigit(code: number): boolean {
  return code >= 48 && code <= 57
}

function isHex(code: number): boolean {
  return isDigit(code) || (code >= 97 && code <= 102)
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
  for (let index = 0; index < value.length; index += 1) {
    const code = value.charCodeAt(index)
    out += code >= 65 && code <= 90 ? String.fromCharCode(code + 32) : value[index]
  }
  return out
}

function prepare(input: string): RuleCheck {
  if (input.length > maxInputLength) return { ok: false, code: "tooLong" }
  const value = lowerAscii(trimSpaces(input))
  if (value === "") return { ok: false, code: "empty" }
  if (value.includes("://")) return { ok: false, code: "scheme" }
  if (value.includes("/") || value.includes("?") || value.includes("#")) return { ok: false, code: "path" }
  if (value.includes(":")) return { ok: false, code: "port" }
  return { ok: true, value }
}

function checkLabel(label: string): RuleErrorCode | null {
  if (label.length === 0 || label.length > maxLabelLength) return "label"
  for (let index = 0; index < label.length; index += 1) {
    const code = label.charCodeAt(index)
    if (!isLetter(code) && !isDigit(code) && code !== 45) return code === 42 ? "wildcard" : "characters"
  }
  if (label.charCodeAt(0) === 45 || label.charCodeAt(label.length - 1) === 45) return "label"
  return null
}

function checkName(value: string): RuleCheck {
  const name = value.endsWith(".") ? value.slice(0, -1) : value
  if (name.length > maxHostnameLength) return { ok: false, code: "tooLong" }
  const labels = name.split(".")
  if (labels.length < 2) return { ok: false, code: "label" }
  for (const label of labels) {
    const problem = checkLabel(label)
    if (problem) return { ok: false, code: problem }
  }
  const top = labels.at(-1) ?? ""
  let numeric = true
  for (let index = 0; index < top.length; index += 1) {
    if (!isDigit(top.charCodeAt(index))) numeric = false
  }
  if (numeric) return { ok: false, code: "label" }
  return { ok: true, value: name }
}

export function checkHostname(input: string): RuleCheck {
  const prepared = prepare(input)
  if (!prepared.ok) return prepared
  return checkName(prepared.value)
}

export function checkHostPattern(input: string): RuleCheck {
  const prepared = prepare(input)
  if (!prepared.ok) return prepared
  const value = prepared.value
  if (!value.startsWith("*.")) return checkName(value)
  const rest = checkName(value.slice(2))
  if (!rest.ok) return rest
  return { ok: true, value: `*.${rest.value}` }
}

export function matchesHostPattern(host: string, pattern: string): boolean {
  const name = lowerAscii(trimSpaces(host))
  const bare = name.endsWith(".") ? name.slice(0, -1) : name
  if (!pattern.startsWith("*.")) return bare === pattern
  const suffix = pattern.slice(1)
  return bare.length > suffix.length && bare.endsWith(suffix)
}

function checkIpv4(value: string): boolean {
  const parts = value.split(".")
  if (parts.length !== 4) return false
  return parts.every((part) => {
    if (part.length === 0 || part.length > 3) return false
    for (let index = 0; index < part.length; index += 1) {
      if (!isDigit(part.charCodeAt(index))) return false
    }
    if (part.length > 1 && part.startsWith("0")) return false
    return Number(part) <= 255
  })
}

function checkIpv6(value: string): boolean {
  if (value.length < 2 || value.length > 45) return false
  const halves = value.split("::")
  if (halves.length > 2) return false
  const groups = halves.map((half) => (half === "" ? [] : half.split(":")))
  const all = groups.flat()
  let count = 0
  for (let index = 0; index < all.length; index += 1) {
    const group = all[index] ?? ""
    const isLast = index === all.length - 1
    if (isLast && group.includes(".")) {
      if (!checkIpv4(group)) return false
      count += 2
      continue
    }
    if (group.length === 0 || group.length > 4) return false
    for (let char = 0; char < group.length; char += 1) {
      if (!isHex(group.charCodeAt(char))) return false
    }
    count += 1
  }
  return halves.length === 2 ? count < 8 : count === 8
}

export function checkIpAddress(input: string): RuleCheck {
  if (input.length > maxInputLength) return { ok: false, code: "tooLong" }
  const value = lowerAscii(trimSpaces(input))
  if (value === "") return { ok: false, code: "empty" }
  if (checkIpv4(value) || checkIpv6(value)) return { ok: true, value }
  return { ok: false, code: "address" }
}

export function checkNewRule(
  check: RuleCheck,
  existing: readonly string[],
  limit = Number.POSITIVE_INFINITY,
): RuleCheck {
  if (!check.ok) return check
  if (existing.length >= limit) return { ok: false, code: "limit" }
  if (existing.some((entry) => lowerAscii(entry) === check.value)) return { ok: false, code: "duplicate" }
  return check
}

export const defaultRuleErrorText: Record<RuleErrorCode, string> = {
  empty: "Enter a domain",
  tooLong: "This is too long",
  scheme: "Leave out http:// or https://",
  path: "Enter only the domain, without a path",
  port: "Leave out the port",
  characters: "Use letters, digits, hyphens and dots",
  label: "Enter a full domain like example.com",
  wildcard: "A wildcard goes only at the start, as in *.example.com",
  address: "Enter an IPv4 or IPv6 address",
  duplicate: "This is already on the list",
  limit: "The list is full",
}
