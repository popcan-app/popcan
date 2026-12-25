import { SLUG } from "./skills-model"

const NEW_QUERY = "new"

export const NEW_SKILL_PATH = `/skills?${NEW_QUERY}=1`

export function asksForNew(query: URLSearchParams): boolean {
  return query.has(NEW_QUERY)
}

/** The address of a file by its id in the tree, `skill/path/of/the.file`. */
export function skillFilePath(id: string): string {
  return `/skills/${id.split("/").map(encodeURIComponent).join("/")}`
}

/** The id in the tree of the file an address names, or of the skill alone. */
export function skillFileOf(rest: string | undefined): string | undefined {
  if (!rest || !SLUG.test(rest.split("/")[0] ?? "")) return undefined
  return rest.replace(/\/+$/, "")
}
