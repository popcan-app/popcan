import { useLayoutEffect, type RefObject } from "react"

function growsItself(): boolean {
  return typeof CSS !== "undefined" && typeof CSS.supports === "function" && CSS.supports("field-sizing", "content")
}

/** Fits a text area to its text where the browser has no `field-sizing`. */
export function useGrow(ref: RefObject<HTMLTextAreaElement | null>, value: string, enabled: boolean): void {
  useLayoutEffect(() => {
    const field = ref.current
    if (!enabled || !field || field.value !== value || growsItself()) return
    field.style.height = "auto"
    field.style.height = `${field.scrollHeight + field.offsetHeight - field.clientHeight}px`
  }, [ref, value, enabled])
}
