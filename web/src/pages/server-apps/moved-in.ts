import type { Dropped } from "../../lib/dropped"
import { cleanName, COMPOSE, FILES } from "./own-files"

const COMPOSES = [COMPOSE, "compose.yml", "docker-compose.yaml", "docker-compose.yml"]
const OVERRIDES = new Set(COMPOSES.map((name) => name.replace(".y", ".override.y")))
/** A second compose file, and what another Popcan packed beside it. */
const LEFT = new Set([...COMPOSES, "answers.json", "GUIDE.md", "NOTES.md"])

export interface MovedIn {
  compose: File
  override?: File
  env: boolean
  rest: Dropped[]
}

/** A whole compose folder, as it lies on another server: its compose file and what is beside it, without the name of the folder. */
export function movedIn(found: readonly Dropped[]): MovedIn | undefined {
  const main = COMPOSES.flatMap((name) => found.filter((f) => f.path === name || f.path.endsWith(`/${name}`)))
    .filter((f) => f.path.split("/").length <= 2)
    .toSorted((a, b) => a.path.split("/").length - b.path.split("/").length)[0]
  if (!main) return undefined
  const top = main.path.slice(0, main.path.lastIndexOf("/") + 1)
  const moved: MovedIn = { compose: main.file, env: false, rest: [] }
  for (const f of found) {
    if (f === main) continue
    const path = f.path.startsWith(top) ? f.path.slice(top.length) : f.path
    if (OVERRIDES.has(path)) moved.override ??= f.file
    else if (path === ".env") moved.env = true
    else if (!LEFT.has(path))
      moved.rest.push({ path: path.startsWith(`${FILES}/`) ? path.slice(FILES.length + 1) : path, file: f.file })
  }
  return moved
}

const SHORT = /^(\s*-\s*["']?)\.\/([^:"'\s]+)(:[^"'#\s]+.*)$/
const LONG = /^(\s*(?:-\s*)?source:\s*["']?)\.\/([^:"'\s#]+)(["']?\s*(?:#.*)?)$/
const READ_ONLY = /^:[^:]+:(?:[\w,]+,)?ro\b/

/** The compose file with ./files before what now lies there. A folder the app may write to stays the app's own. */
export function pointed(text: string, paths: readonly string[]): string {
  const files = new Set(paths)
  const to = (all: string, before: string, name: string, after: string) => {
    const plain = cleanName(name.replace(/\/+$/, ""))
    const folder = READ_ONLY.test(after) && paths.some((p) => p.startsWith(`${plain}/`))
    return files.has(plain) || folder ? `${before}./${FILES}/${plain}${after}` : all
  }
  return text
    .split("\n")
    .map((line) => line.replace(SHORT, to).replace(LONG, to))
    .join("\n")
}
