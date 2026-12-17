import { plainBody, previewText } from "../comms/comms-format"
import { safeHref } from "../portal/portal-format"

export type StoreBlock =
  | { type: "paragraph"; text: string }
  | { type: "heading"; text: string }
  | { type: "list"; items: readonly string[]; ordered?: boolean }

export type StoreContent = string | readonly StoreBlock[]

export function shortText(value: string | undefined, max: number): string | undefined {
  return value === undefined ? undefined : previewText(value, max) || undefined
}

const maxText = 20_000
const maxTotal = 60_000
const maxBlocks = 200
const maxItems = 100
const bullet = /^\s*(?:[-*•·–‣▪]|\d{1,2}[.)])\s+/

function parse(input: string): StoreBlock[] {
  const blocks: StoreBlock[] = []
  let lines: string[] = []
  let items: string[] = []
  const flush = () => {
    if (lines.length > 0) blocks.push({ type: "paragraph", text: lines.join("\n") })
    if (items.length > 0) blocks.push({ type: "list", items })
    lines = []
    items = []
  }
  for (const line of plainBody(input, maxText).text.split("\n")) {
    if (line.trim() === "") {
      flush()
    } else if (bullet.test(line)) {
      if (lines.length > 0) flush()
      items.push(line.replace(bullet, "").trim())
    } else {
      if (items.length > 0) flush()
      lines.push(line.trim())
    }
  }
  flush()
  return blocks
}

export function storeBlocks(content: StoreContent): StoreBlock[] {
  const blocks = typeof content === "string" ? parse(content) : content
  const out: StoreBlock[] = []
  let total = 0
  const add = (block: StoreBlock) => {
    out.push(block)
    total += sizeOf(block)
  }
  for (const block of blocks) {
    const room = maxTotal - total
    if (out.length >= maxBlocks || room <= 0) break
    if (block.type === "list") {
      const items = block.items
        .slice(0, Math.min(maxItems, Math.ceil(room / 1000)))
        .map((item) => previewText(item, 999))
        .filter((item) => item !== "")
      if (items.length > 0) add({ type: "list", items, ordered: block.ordered })
    } else {
      const text =
        block.type === "heading"
          ? previewText(block.text, 200)
          : plainBody(block.text, Math.min(maxText, room)).text.trim()
      if (text !== "") add({ type: block.type, text })
    }
  }
  return out
}

function sizeOf(block: StoreBlock): number {
  return block.type === "list" ? block.items.reduce((sum, item) => sum + item.length, 0) : block.text.length
}

function cutAt(text: string, limit: number): number {
  const head = text.slice(0, limit)
  const sentence = Math.max(
    head.lastIndexOf(". "),
    head.lastIndexOf("! "),
    head.lastIndexOf("? "),
    head.lastIndexOf("\n"),
  )
  if (sentence > limit / 2) return sentence + 1
  const space = head.lastIndexOf(" ")
  if (space > limit / 2) return space
  const last = head.charCodeAt(limit - 1)
  return last >= 0xd800 && last <= 0xdbff ? limit - 1 : limit
}

export function splitContent(blocks: readonly StoreBlock[], limit: number): { lead: StoreBlock[]; rest: StoreBlock[] } {
  const room = Number.isFinite(limit) ? Math.max(40, Math.floor(limit)) : 480
  const lead: StoreBlock[] = []
  let used = 0
  for (const [index, block] of blocks.entries()) {
    const size = sizeOf(block)
    const first = lead.every((shown) => shown.type === "heading")
    if (used + size <= room || (first && size <= room * 1.5)) {
      lead.push(block)
      used += size
      continue
    }
    const after = blocks.slice(index + 1)
    if (first && block.type === "paragraph") {
      const at = cutAt(block.text, room)
      return {
        lead: [...lead, { type: "paragraph", text: block.text.slice(0, at).trimEnd() }],
        rest: [{ type: "paragraph", text: block.text.slice(at).trimStart() }, ...after],
      }
    }
    if (first && block.type === "list") {
      const more = block.items.slice(3)
      return {
        lead: [...lead, { ...block, items: block.items.slice(0, 3) }],
        rest: more.length > 0 ? [{ ...block, items: more }, ...after] : after,
      }
    }
    if (lead.length === 0) return { lead: [block], rest: after }
    const heading = lead.at(-1)
    if (heading?.type === "heading" && lead.length > 1) {
      return { lead: lead.slice(0, -1), rest: [heading, block, ...after] }
    }
    return { lead, rest: [block, ...after] }
  }
  return { lead, rest: [] }
}

export function releaseItems(content: string | readonly string[], max = 50): string[] {
  const lines = typeof content === "string" ? plainBody(content, maxText).text.split("\n") : content
  return lines
    .map((line) => previewText(line.replace(bullet, ""), 600))
    .filter((line) => line !== "")
    .slice(0, max)
}

const mail = /^mailto:[a-z0-9.!#$'*+/=^_`{|}~-]+@[a-z0-9.-]+\.[a-z0-9-]{2,}$/i

export function storeHref(href: string | undefined): string | undefined {
  const value = href?.trim() ?? ""
  return value.length <= 320 && mail.test(value) ? value : safeHref(href)
}
