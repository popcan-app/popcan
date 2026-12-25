const LOOK_FOR_MS = 4_000
const SHOWN_MS = 2_200

/** The row whose name a search result carries. */
export function rowNamed(root: ParentNode, label: string): HTMLElement | undefined {
  const text = [...root.querySelectorAll<HTMLElement>("div, span, p, label, h2, h3, h4, legend, button")].find(
    (e) => e.childElementCount === 0 && e.textContent?.trim() === label,
  )
  const named = text ?? [...root.querySelectorAll<HTMLElement>("[aria-label]")].find((e) => e.ariaLabel === label)
  return named?.closest<HTMLElement>("[data-slot=settings-row], [data-slot=link-row], button, label") ?? named
}

function show(row: HTMLElement): () => void {
  if (!row.matches("a[href], button")) row.tabIndex = -1
  row.classList.add("bg-hover")
  row.scrollIntoView?.({ block: "center" })
  row.focus({ preventScroll: true })
  const timer = setTimeout(() => row.classList.remove("bg-hover"), SHOWN_MS)
  return () => {
    clearTimeout(timer)
    row.classList.remove("bg-hover")
  }
}

/** Brings a row into view and gives it the focus, also when the page loads it only after a while. */
export function showRow(root: HTMLElement, label: string): () => void {
  const row = rowNamed(root, label)
  if (row) return show(row)
  let hide: (() => void) | undefined
  const watch = new MutationObserver(() => {
    const late = rowNamed(root, label)
    if (!late) return
    stop()
    hide = show(late)
  })
  const timer = setTimeout(() => watch.disconnect(), LOOK_FOR_MS)
  const stop = () => {
    clearTimeout(timer)
    watch.disconnect()
  }
  watch.observe(root, { childList: true, subtree: true })
  return () => {
    stop()
    hide?.()
  }
}
