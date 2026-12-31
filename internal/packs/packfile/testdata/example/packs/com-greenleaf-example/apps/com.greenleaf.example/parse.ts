import type { Node, Promo } from "./types"

export function fromScreen(root: Node, only: string): Promo[] {
  const found: Promo[] = []
  const walk = (n: Node) => {
    const text = n.text?.trim() ?? ""
    if (n.resource?.endsWith(":id/promo_title") && text) found.push({ title: text, until: "" })
    const last = found.at(-1)
    if (n.resource?.endsWith(":id/promo_until") && last) last.until = text.match(/\d{4}-\d{2}-\d{2}/)?.[0] ?? ""
    n.children?.forEach(walk)
  }
  walk(root)
  return found.filter((p) => p.title.toLowerCase().includes(only.toLowerCase()))
}
