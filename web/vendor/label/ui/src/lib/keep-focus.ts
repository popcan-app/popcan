import { useEffect, useRef } from "react"

/** Whether the focused element went away, which leaves the focus on the page itself. */
export function focusIsLost(doc: Pick<Document, "activeElement" | "body">): boolean {
  return doc.activeElement === null || doc.activeElement === doc.body
}

/** Keeps the focus in a group of actions when the pressed one is replaced by what it started. */
export function useKeepFocus<T extends HTMLElement>(stage: string) {
  const ref = useRef<T>(null)
  const pressed = useRef(false)
  const seen = useRef(stage)
  useEffect(() => {
    if (seen.current === stage) return
    seen.current = stage
    if (!pressed.current) return
    pressed.current = false
    const el = ref.current
    if (el && focusIsLost(el.ownerDocument)) el.focus({ preventScroll: true })
  }, [stage])
  return {
    ref,
    onClickCapture: () => {
      pressed.current = true
    },
  }
}
