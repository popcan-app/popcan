import type { KeyboardEvent } from "react"
import { nextIndex } from "./comms-format"

export function moveListFocus(event: KeyboardEvent<HTMLElement>, selector: string) {
  if (event.defaultPrevented) return
  const items = [...event.currentTarget.querySelectorAll<HTMLElement>(selector)]
  const active = document.activeElement
  const index = items.findIndex((item) => item === active)
  const next = nextIndex(event.key, index, items.length)
  if (next === null) return
  event.preventDefault()
  items[next]?.focus()
}
