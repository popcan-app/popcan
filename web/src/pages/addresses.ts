import type { RecentItem } from "../api/api.gen"

export const MAX_PROMPT = 2000
export const STORAGE_PATH = "/settings/system/storage"
export const AGENTS_PATH = "/settings/agents"

/** Home with a task filled in and the cursor behind it. The owner starts it; an address never starts anything. */
export function agentPath(prompt: string): string {
  return `/?prompt=${encodeURIComponent(prompt.trim().slice(0, MAX_PROMPT))}`
}

export const chatPath = (id: string): string => `/agent/${encodeURIComponent(id)}`

export const runPath = (id: string): string => `/tasks/${encodeURIComponent(id)}`

export const recentPath = (item: Pick<RecentItem, "kind" | "id">): string =>
  item.kind === "chat" ? chatPath(item.id) : runPath(item.id)
