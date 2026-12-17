const PACKAGE = /^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)+$/

/** Where an address from before the Apps section leads now. */
export function movedTo(location: string): string | undefined {
  const [path = "", search = ""] = location.split("?")
  const q = new URLSearchParams(search)
  if (path === "/devices" || path.startsWith("/devices/")) {
    const display = q.get("display") ?? ""
    return /^\d{1,7}$/.test(display) ? `/apps?display=${Number(display)}` : "/apps/phone"
  }
  if (path === "/apps/phone/extras") return "/apps/phone/services"
  if (path === "/settings/apps") return "/apps/phone/new-apps"
  const user = q.get("user")
  if (user === null || !path.startsWith("/apps/")) return undefined
  const app = path.slice("/apps/".length).replace(/\/$/, "")
  if (!PACKAGE.test(app)) return undefined
  return /^\d{1,3}$/.test(user) && Number(user) > 0 ? `/apps/${app}@${Number(user)}` : `/apps/${app}`
}
