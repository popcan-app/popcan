export const maxQueryLength = 200

export interface Command {
  id: string
  label: string
  keywords?: readonly string[]
  disabled?: boolean
}

export interface CommandGroup<C extends Command = Command> {
  id: string
  label: string
  items: readonly C[]
}

function isBoundary(text: string, index: number): boolean {
  if (index === 0) return true
  const before = text[index - 1] ?? ""
  return before === " " || before === "-" || before === "_" || before === "/" || before === "."
}

export function score(query: string, text: string): number {
  const q = query.trim().toLowerCase().slice(0, maxQueryLength)
  if (q === "") return 0
  const t = text.toLowerCase()
  const at = t.indexOf(q)
  if (at !== -1) return 1000 - at + (isBoundary(t, at) ? 200 : 0) + (q.length === t.length ? 300 : 0)
  let total = 0
  let from = 0
  let previous = -2
  for (const char of q) {
    if (char === " ") continue
    const found = t.indexOf(char, from)
    if (found === -1) return -1
    total += found === previous + 1 ? 8 : 1
    if (isBoundary(t, found)) total += 6
    previous = found
    from = found + 1
  }
  return total
}

export function bestScore(query: string, command: Command): number {
  let best = score(query, command.label)
  for (const keyword of command.keywords ?? []) best = Math.max(best, score(query, keyword) - 50)
  return best
}

export function filterCommands<C extends Command>(
  groups: readonly CommandGroup<C>[],
  query: string,
  limit: number,
): CommandGroup<C>[] {
  let left = Math.max(0, limit)
  const result: CommandGroup<C>[] = []
  for (const group of groups) {
    if (left === 0) break
    const ranked = group.items
      .map((item, index) => ({ item, index, score: bestScore(query, item) }))
      .filter((entry) => entry.score >= 0)
      .toSorted((a, b) => b.score - a.score || a.index - b.index)
      .slice(0, left)
      .map((entry) => entry.item)
    if (ranked.length > 0) {
      result.push({ ...group, items: ranked })
      left -= ranked.length
    }
  }
  return result
}
