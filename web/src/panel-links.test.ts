import { expect, test } from "bun:test"
import { linkPath } from "./lib/links"
import { match } from "./lib/router"
import { appPath, TABS } from "./pages/apps-model"
import { PHONE_PAGES, phonePath, phoneViewOf } from "./pages/phone-view"
import { AGENT_PARTS, agentPartPath, SETTINGS_TABS } from "./pages/settings-model"
import { ROUTES } from "./routes"
import { sectionOf, SECTIONS } from "./shell/sections"

const web = new URL(".", import.meta.url).pathname
const server = new URL("../../internal/", import.meta.url).pathname
const ID = "com.example.id"
const NOT_PAGES = ["/api/", "/media/", "/data/", "/oauth/mcp", "/setup", "/recover"]

async function sources(root: string, glob: string): Promise<[string, string][]> {
  const files = [...new Bun.Glob(glob).scanSync(root)].filter((f) => !/\.test\.|_test\.go$|testkit|\.gen\./.test(f))
  return Promise.all(files.map(async (f): Promise<[string, string]> => [f, await Bun.file(root + f).text()]))
}

/** Why an address leads nowhere in particular, or undefined when it opens the page it names. */
function wrong(link: string): string | undefined {
  const [path = "", search = ""] = link.split("?")
  const route = ROUTES.find((r) => match(r.path, link))
  if (!route) return "no route"
  const found = match(route.path, link)?.params ?? {}
  if (route.section === "apps" && found["app"] && !found["app"].includes(".")) return "no such page of Apps"
  if (route.section === "settings" && found["tab"] && found["tab"] !== ID)
    if (!SETTINGS_TABS.some((x) => x === found["tab"])) return "no such tab"
  if (
    route.section === "settings" &&
    found["part"] &&
    found["part"] !== ID &&
    !AGENT_PARTS.some((x) => x === found["part"])
  )
    return "no such part of the agent settings"
  const view = phoneViewOf(path)
  if (route.section === "phone" && found["part"] && found["part"] !== ID && view.kind === "part")
    if (view.part !== found["part"]) return "no such page of the phone"
  if (new URLSearchParams(search).has("display") && route.section !== "phone") return "a display is on the phone"
  return undefined
}

const bad = (links: readonly [string, string][]) =>
  links.flatMap(([from, link]) => {
    const why = wrong(link)
    return why ? [`${from}: ${link}: ${why}`] : []
  })

test("the check knows an address that leads nowhere", () => {
  for (const old of [
    "/devices",
    "/apps/phone",
    "/apps/phone/copies",
    "/apps?display=2",
    "/settings/apps",
    "/phone/x",
    "/agent",
    "/agent?tab=settings",
    "/settings/agents/x",
  ])
    expect([old, wrong(old) !== undefined]).toEqual([old, true])
})

test("every address written in the panel opens a page", async () => {
  const links: [string, string][] = []
  for (const [file, text] of await sources(web, "**/*.{ts,tsx}")) {
    if (file === "routes.tsx") continue
    for (const m of text.matchAll(/(["`])(?:go:)?(\/[a-z](?:\$\{[^{}]*\}|(?!\1)[^\n\s${}])*)\1/g)) {
      const link = (m[2] ?? "").replace(/\$\{[^{}]*\}/g, ID)
      if (!link.includes("/:") && !NOT_PAGES.some((p) => link.startsWith(p))) links.push([file, link])
    }
  }
  const seen = links.map(([, link]) => link)
  for (const known of ["/phone", "/phone/screen", "/phone/new-apps", `/phone?display=${ID}`, "/settings/agents"])
    expect(seen).toContain(known)
  expect(bad(links)).toEqual([])
})

test("every address the panel puts together opens its page", () => {
  const links: [string, string][] = SECTIONS.map((s) => [s.id, s.path])
  for (const part of ["main", ...PHONE_PAGES] as const) links.push(["phone", phonePath(part, 1)])
  for (const tab of TABS) links.push(["app", appPath(ID, tab)])
  for (const part of AGENT_PARTS) links.push(["agents", agentPartPath(part)])
  for (const tab of SETTINGS_TABS) links.push(["settings", `/settings/${tab}`])
  expect(bad(links)).toEqual([])
  for (const r of ROUTES) if (!r.path.includes(":") && !r.path.includes("*")) expect(wrong(r.path)).toBeUndefined()
  for (const s of SECTIONS) expect(ROUTES.find((r) => r.path === sectionOf(s.id).path)?.section).toBe(s.id)
})

test("every address the server sends opens a page", async () => {
  const links: [string, string][] = []
  for (const [file, text] of await sources(server, "**/*.go")) {
    for (const m of text.matchAll(/\bLink:\s*"(\/[^"]*)"/g)) links.push([file, m[1] ?? ""])
    if (file.startsWith("toolbox/"))
      for (const m of text.matchAll(/\b\w+Path\s*=\s*"(\/[^"]*)"/g)) {
        const base = m[1] ?? ""
        links.push([file, base === "/pages/" ? `${base}${ID}/${ID}` : base.endsWith("/") ? base + ID : base])
      }
    if (file === "widgetdef/taps.go")
      for (const m of (/var Pages = \[\]string\{([^}]*)\}/.exec(text)?.[1] ?? "").matchAll(/"([^"]*)"/g)) {
        links.push([file, m[1] ?? ""])
        expect(linkPath(`open:${m[1]}`)).toBe(m[1])
      }
  }
  const seen = links.map(([, link]) => link)
  for (const known of ["/wallet", "/backups", "/support", `/inbox/${ID}`, `/skills/${ID}`])
    expect(seen).toContain(known)
  expect(bad(links)).toEqual([])
})
