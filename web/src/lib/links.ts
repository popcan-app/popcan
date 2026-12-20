const panelPages = new Set([
  "/achievements",
  "/backups",
  "/calendar",
  "/contacts",
  "/inbox",
  "/settings",
  "/stash",
  "/support",
  "/wallet",
])
const slugRe = /^[a-z](?:[a-z0-9-]{0,62}[a-z0-9])?$/
const pageRe = /^[A-Za-z0-9_][A-Za-z0-9_-]{0,63}$/
const keyRe = /^[a-z][A-Za-z0-9_]{0,31}$/
const valueRe = /^[A-Za-z0-9._-]{1,64}$/
const MAX_PARAMS = 8
const MAX_LINK = 1024

/** The params of a page as the server keeps them: k=v&k=v sorted by key, or undefined when they break its rules. */
export function pageQuery(params: Iterable<[string, string]>): string | undefined {
  const pairs = [...params]
  if (pairs.length > MAX_PARAMS) return undefined
  const keys = new Set<string>()
  for (const [k, v] of pairs) {
    if (!keyRe.test(k) || !valueRe.test(v) || keys.has(k)) return undefined
    keys.add(k)
  }
  return pairs
    .toSorted(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))
    .map(([k, v]) => `${k}=${v}`)
    .join("&")
}

function pagePath(rest: string): string | undefined {
  const [where = "", query, extra] = rest.split("?")
  if (extra !== undefined) return undefined
  const [slug = "", name = "", more] = where.split("/")
  if (more !== undefined || !slugRe.test(slug) || slug === "types" || !pageRe.test(name)) return undefined
  if (query === undefined) return `/pages/${slug}/${name}`
  const pairs = query.split("&").map((p) => p.split("=") as [string, string?])
  if (pairs.some(([, v, ...tail]) => v === undefined || tail.length > 0)) return undefined
  const sorted = pageQuery(pairs as [string, string][])
  if (!sorted || sorted !== query) return undefined
  return `/pages/${slug}/${name}?${query}`
}

/** The panel's path an open: action leads to, read as the server reads it; undefined for anything else. */
export function linkPath(action: string): string | undefined {
  if (action.length > MAX_LINK) return undefined
  if (action.startsWith("open:page:")) return pagePath(action.slice("open:page:".length))
  if (!action.startsWith("open:")) return undefined
  const route = action.slice("open:".length)
  return panelPages.has(route) ? route : undefined
}

/** Whether a path the server answered a tap with is one of the panel's own. */
export function panelPath(path: string): boolean {
  if (panelPages.has(path)) return true
  return path.startsWith("/pages/") && linkPath(`open:page:${path.slice("/pages/".length)}`) === path
}
