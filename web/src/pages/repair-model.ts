import type { A11yFix, InboxItem } from "../api/api.gen"
import type { MessageKey } from "../i18n"

export const FIX_ROLES = [
  "button",
  "link",
  "checkbox",
  "switch",
  "radio",
  "slider",
  "progressbar",
  "textbox",
  "tab",
  "heading",
  "text",
  "image",
  "list",
  "listitem",
  "tablist",
  "pane",
  "group",
] as const
export type FixRole = (typeof FIX_ROLES)[number]

export const roleKey = (r: FixRole) => `a11y.fix.roleOf.${r}` as MessageKey

/** The fixes a dialog's answers make, against what the element shows now. */
export function fixesOf(
  pkg: string,
  key: string,
  now: { name: string; role: string },
  next: { name: string; role: string; hide: boolean; phrase: string },
): Omit<A11yFix, "id" | "createdAt">[] {
  if (next.hide) return [{ package: pkg, kind: "hide", target: key }]
  const out: Omit<A11yFix, "id" | "createdAt">[] = []
  const name = next.name.trim()
  if (name && name !== now.name) out.push({ package: pkg, kind: "rename", target: key, name })
  if (next.role !== now.role) out.push({ package: pkg, kind: "role", target: key, role: next.role })
  const phrase = next.phrase.trim()
  if (phrase) out.push({ package: pkg, kind: "command", target: key, phrase })
  return out
}

/** The one pending approval whose voice code is these digits, or why there is none. */
export function byVoiceCode(items: readonly InboxItem[], code: string): InboxItem | "none" | "many" {
  const found = items.filter((i) => i.kind === "approval" && i.status === "pending" && i.voiceCode === code)
  if (found.length === 0) return "none"
  if (found.length > 1) return "many"
  return found[0] ?? "none"
}

/** "4 2" for "42": how the panel shows and says a voice code. */
export const spokenCode = (code: string) => code.split("").join(" ")

/** What a fix's key shows a person: the view id's name, the element's name, or the key itself. */
export function targetName(key: string): string {
  if (key.startsWith("v:")) {
    const id = key.slice(2).replace(/#\d+$/, "")
    return id.slice(id.lastIndexOf("/") + 1) || id
  }
  if (key.startsWith("t:")) {
    const rest = key.slice(2).replace(/#\d+$/, "")
    const at = rest.indexOf(":")
    return at >= 0 ? rest.slice(at + 1) : rest
  }
  return key
}

/** The fixes by app, apps in name order, each app's fixes oldest first. */
export function byApp(fixes: readonly A11yFix[]): [string, A11yFix[]][] {
  const m = new Map<string, A11yFix[]>()
  for (const f of fixes) m.set(f.package, [...(m.get(f.package) ?? []), f])
  return [...m.entries()]
    .map(([p, list]): [string, A11yFix[]] => [p, list.toSorted((a, b) => a.createdAt - b.createdAt)])
    .toSorted((a, b) => a[0].localeCompare(b[0]))
}
