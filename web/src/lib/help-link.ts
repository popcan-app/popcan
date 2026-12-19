/** The secret of a help link from the path of its page, or undefined. */
export function tokenOf(path: string): string | undefined {
  const m = /^\/help\/([A-Za-z0-9_-]{20,100})$/.exec(path)
  return m?.[1]
}
