import type { KeyboardEvent } from "react"

export function nextIndex(key: string, index: number, count: number): number | null {
  if (count <= 0) return null
  if (key === "Home") return 0
  if (key === "End") return count - 1
  if (key === "ArrowDown") return Math.min(count - 1, index + 1)
  if (key === "ArrowUp") return Math.max(0, index - 1)
  return null
}

export function moveListFocus(event: KeyboardEvent<HTMLElement>, itemSelector: string): void {
  if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey || event.nativeEvent.isComposing) return
  const items = [...event.currentTarget.querySelectorAll<HTMLElement>(itemSelector)]
  const index = items.indexOf(document.activeElement as HTMLElement)
  const fromSearch =
    index === -1 &&
    event.key === "ArrowDown" &&
    event.target instanceof HTMLInputElement &&
    event.target.type === "search"
  if (index === -1 && !fromSearch) return
  const next = nextIndex(event.key, index, items.length)
  if (next === null) return
  event.preventDefault()
  items[next]?.focus()
}
