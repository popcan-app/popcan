export function composeHandlers<E>(
  theirs: ((event: E) => void) | undefined,
  ours: (event: E) => void,
): (event: E) => void {
  return (event) => {
    theirs?.(event)
    if (!(event as { defaultPrevented?: boolean }).defaultPrevented) ours(event)
  }
}
