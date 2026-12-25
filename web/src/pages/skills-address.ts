const NEW_QUERY = "new"

export const NEW_SKILL_PATH = `/skills?${NEW_QUERY}=1`

export function asksForNew(query: URLSearchParams): boolean {
  return query.has(NEW_QUERY)
}
