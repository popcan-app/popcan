export type Inline =
  | { type: "text"; text: string }
  | { type: "code"; text: string }
  | { type: "break" }
  | { type: "strong" | "em" | "del"; children: Inline[] }
  | { type: "link"; href: string; host: string; children: Inline[] }

export type Block =
  | { type: "heading"; level: number; children: Inline[] }
  | { type: "paragraph"; children: Inline[] }
  | { type: "code"; text: string; lang?: string }
  | { type: "quote"; blocks: Block[] }
  | { type: "list"; ordered: boolean; start: number; items: Block[][] }
  | { type: "rule" }

const MAX_DEPTH = 6
const punctuation = /[!-/:-@[-`{-~]/
const word = /[\p{L}\p{N}]/u

export function safeLink(raw: string): { href: string; host: string } | undefined {
  try {
    const url = new URL(raw)
    if ((url.protocol !== "https:" && url.protocol !== "http:") || url.username || url.password) return undefined
    return { href: url.href, host: url.host }
  } catch {
    return undefined
  }
}

const unescape = (s: string) => s.replaceAll(/\\([!-/:-@[-`{-~])/g, "$1")

class Inlines {
  readonly #src: string
  readonly #depth: number
  readonly #missing = new Set<string>()
  /** Where the ] of the last [ stands that was no link: every [ before it ends there too. */
  #noLink = -1

  constructor(src: string, depth: number) {
    this.#src = src
    this.#depth = depth
  }

  #close(mark: string, from: number): number {
    const src = this.#src
    if (this.#missing.has(mark)) return -1
    for (let i = from; i < src.length; i++) {
      if (src[i] === "\\") {
        i++
        continue
      }
      if (!src.startsWith(mark, i)) continue
      const single = mark.length === 1
      if (single && mark !== "]" && src[i + 1] === mark) {
        i++
        continue
      }
      if (mark !== "]" && (i === from || /\s/.test(src[i - 1] ?? ""))) continue
      if (mark.startsWith("_") && word.test(src[i + mark.length] ?? "")) continue
      return i
    }
    this.#missing.add(mark)
    return -1
  }

  #inside(text: string): Inline[] {
    return this.#depth >= MAX_DEPTH ? [{ type: "text", text: unescape(text) }] : parseInline(text, this.#depth + 1)
  }

  #code(i: number): { node: Inline; end: number } | undefined {
    const ticks = /^`+/.exec(this.#src.slice(i, i + 20))?.[0]
    if (!ticks || this.#missing.has(ticks)) return undefined
    const from = i + ticks.length
    const end = this.#src.indexOf(ticks, from)
    if (end < 0) {
      this.#missing.add(ticks)
      return undefined
    }
    const text = this.#src.slice(from, end).replaceAll("\n", " ")
    return {
      node: {
        type: "code",
        text: text.startsWith(" ") && text.endsWith(" ") && text.trim() !== "" ? text.slice(1, -1) : text,
      },
      end: end + ticks.length,
    }
  }

  #link(i: number): { nodes: Inline[]; end: number } | undefined {
    const picture = this.#src[i] === "!"
    const from = i + (picture ? 2 : 1)
    if (from <= this.#noLink) return undefined
    const close = this.#close("]", from)
    if (close < 0) return undefined
    const to =
      /^\(\s*<?([^\s<>()]{1,2000}(?:\([^\s<>()]{0,200}\)[^\s<>()]{0,2000})?)>?(?:\s+"[^"\n]{0,300}")?\s*\)/.exec(
        this.#src.slice(close + 1, close + 3000),
      )
    if (!to) {
      this.#noLink = close
      return undefined
    }
    const label = this.#src.slice(from, close)
    const end = close + 1 + to[0].length
    if (picture) return { nodes: [{ type: "text", text: unescape(label) }], end }
    const link = safeLink(unescape(to[1] ?? ""))
    const children = this.#inside(label)
    return { nodes: link ? [{ type: "link", ...link, children }] : children, end }
  }

  #mark(i: number): { node: Inline; end: number } | undefined {
    const src = this.#src
    const c = src[i] ?? ""
    for (const [mark, type] of [
      [c + c, c === "~" ? "del" : "strong"],
      [c, "em"],
    ] as const) {
      if (!src.startsWith(mark, i) || mark === "~") continue
      const from = i + mark.length
      if (!src[from] || /\s/.test(src[from]) || (c === "_" && word.test(src[i - 1] ?? ""))) continue
      const end = this.#close(mark, from)
      if (end > from) return { node: { type, children: this.#inside(src.slice(from, end)) }, end: end + mark.length }
    }
    return undefined
  }

  parse(): Inline[] {
    const src = this.#src
    const out: Inline[] = []
    let text = ""
    const push = (...nodes: Inline[]) => {
      if (text) out.push({ type: "text", text })
      text = ""
      out.push(...nodes)
    }
    let i = 0
    while (i < src.length) {
      const c = src[i] ?? ""
      const next = src[i + 1] ?? ""
      if (c === "\\" && (punctuation.test(next) || next === "\n")) {
        if (next === "\n") push({ type: "break" })
        else text += next
        i += 2
        continue
      }
      if (c === "\n") {
        const hard = text.endsWith("  ")
        text = text.trimEnd()
        if (hard) push({ type: "break" })
        else text += " "
        i++
        continue
      }
      let found: { nodes: Inline[]; end: number } | undefined
      if (c === "`") {
        const code = this.#code(i)
        found = code && { nodes: [code.node], end: code.end }
        if (!found) {
          const run = /^`+/.exec(src.slice(i, i + 20))?.[0] ?? c
          text += run
          i += run.length
          continue
        }
      } else if (c === "[" || (c === "!" && next === "[")) found = this.#link(i)
      else if (c === "<") {
        const auto = /^<(https?:\/\/[^\s<>]{1,2000})>/.exec(src.slice(i, i + 2010))
        const link = auto?.[1] ? safeLink(auto[1]) : undefined
        if (auto && link)
          found = {
            nodes: [{ type: "link", ...link, children: [{ type: "text", text: link.href }] }],
            end: i + auto[0].length,
          }
      } else if (c === "*" || c === "_" || c === "~") {
        const marked = this.#mark(i)
        found = marked && { nodes: [marked.node], end: marked.end }
      }
      if (found) {
        push(...found.nodes)
        i = found.end
      } else {
        text += c
        i++
      }
    }
    push()
    return out
  }
}

function parseInline(src: string, depth = 0): Inline[] {
  return new Inlines(src, depth).parse()
}

const fenceRe = /^ {0,3}(`{3,}|~{3,})([^`]*)$/
const headingRe = /^ {0,3}(#{1,6})[ \t]+(.*)$/
const ruleRe = /^ {0,3}(?:(?:\*[ \t]*){3,}|(?:-[ \t]*){3,}|(?:_[ \t]*){3,})$/
const quoteRe = /^ {0,3}> ?/
const itemRe = /^( {0,3})([-*+]|(\d{1,9})[.)])( {1,4}|$)/

function headingText(line: string): string {
  const text = line.trimEnd()
  let end = text.length
  while (text[end - 1] === "#") end--
  if (end === text.length) return text
  return end === 0 || text[end - 1] === " " ? text.slice(0, end).trimEnd() : text
}

const starts = (line: string) =>
  fenceRe.test(line) || headingRe.test(line) || ruleRe.test(line) || quoteRe.test(line) || itemRe.test(line)

const blank = (line: string | undefined) => line === undefined || line.trim() === ""

function parseLines(lines: readonly string[], depth: number): Block[] {
  const out: Block[] = []
  let i = 0
  const at = () => lines[i] ?? ""
  while (i < lines.length) {
    const line = at()
    const fenceMatch = fenceRe.exec(line)
    const fence = fenceMatch?.[1]
    const heading = headingRe.exec(line)
    const item = itemRe.exec(line)
    if (blank(line)) i++
    else if (fence) {
      const body: string[] = []
      for (i++; i < lines.length && !(at().trim().startsWith(fence) && /^[`~]+$/.test(at().trim())); i++)
        body.push(at())
      i++
      const lang = /^[\w+#.-]{1,32}/.exec(fenceMatch?.[2]?.trim() ?? "")?.[0]
      out.push(lang ? { type: "code", text: body.join("\n"), lang } : { type: "code", text: body.join("\n") })
    } else if (heading) {
      out.push({
        type: "heading",
        level: heading[1]?.length ?? 1,
        children: parseInline(headingText(heading[2] ?? "")),
      })
      i++
    } else if (ruleRe.test(line)) {
      out.push({ type: "rule" })
      i++
    } else if (quoteRe.test(line) && depth < MAX_DEPTH) {
      const body: string[] = []
      for (; i < lines.length && (quoteRe.test(at()) || (!blank(at()) && !starts(at()))); i++)
        body.push(at().replace(quoteRe, ""))
      out.push({ type: "quote", blocks: parseLines(body, depth + 1) })
    } else if (item && depth < MAX_DEPTH) {
      const ordered = item[3] !== undefined
      const items: Block[][] = []
      for (;;) {
        const m = itemRe.exec(at())
        if (!m || (m[3] !== undefined) !== ordered || ruleRe.test(at())) break
        const indent = m[0].length
        const body = [at().slice(indent)]
        for (i++; i < lines.length; i++) {
          if (blank(at())) {
            if (blank(lines[i + 1]) || !/^\s{2}/.test(lines[i + 1] ?? "")) break
            body.push("")
          } else if (/^\s{2}/.test(at())) body.push(at().replace(new RegExp(`^\\s{1,${Math.max(2, indent)}}`), ""))
          else if (starts(at()) || blank(lines[i - 1])) break
          else body.push(at())
        }
        items.push(parseLines(body, depth + 1))
        while (i < lines.length && blank(at()) && itemRe.test(lines[i + 1] ?? "")) i++
      }
      out.push({ type: "list", ordered, start: Number(item[3] ?? 1), items })
    } else {
      const body = [line.trimStart()]
      for (i++; i < lines.length && !blank(at()) && !starts(at()); i++) body.push(at().trimStart())
      out.push({ type: "paragraph", children: parseInline(body.join("\n").trimEnd()) })
    }
  }
  return out
}

export const MAX_MARKDOWN_LENGTH = 200_000

export function parseMarkdown(src: string): Block[] {
  const text = src.length > MAX_MARKDOWN_LENGTH ? src.slice(0, MAX_MARKDOWN_LENGTH) : src
  return parseLines(text.replaceAll("\r\n", "\n").replaceAll("\t", "    ").split("\n"), 0)
}
