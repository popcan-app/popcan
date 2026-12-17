import { expect, test } from "bun:test"
import { parseMarkdown, safeLink, type Block, type Inline } from "./markdown"

const words = (nodes: readonly Inline[]): string =>
  nodes
    .map((n) => ("children" in n ? `<${n.type}>${words(n.children)}</>` : n.type === "break" ? "|" : n.text))
    .join("")
const first = (src: string) => {
  const b = parseMarkdown(src)[0]
  return b && "children" in b ? words(b.children) : undefined
}

const kinds = (bs: readonly Block[]) => bs.map((b) => b.type)

test("marks, code and links are read", () => {
  expect(first("a **b *c* d** and ~~e~~ `f * g`")).toBe("a <strong>b <em>c</> d</> and <del>e</> f * g")
  expect(first("snake_case_name 2 * 3 * 4 and _so_")).toBe("snake_case_name 2 * 3 * 4 and <em>so</>")
  expect(first("one\ntwo  \nthree\\\nfour")).toBe("one two|three|four")
  expect(parseMarkdown('[the **shop**](https://shop.example/a?b=1 "t")')).toEqual([
    {
      type: "paragraph",
      children: [
        {
          type: "link",
          href: "https://shop.example/a?b=1",
          host: "shop.example",
          children: [
            { type: "text", text: "the " },
            { type: "strong", children: [{ type: "text", text: "shop" }] },
          ],
        },
      ],
    },
  ])
})

test("text from the data stays as it was", () => {
  expect(first("\\*\\*not\\*\\* \\[a\\]\\(https\\:\\/\\/x\\.example\\) 1\\. \\<b\\>")).toBe(
    "**not** [a](https://x.example) 1. <b>",
  )
})

test("only web addresses are links, and they never hide a name", () => {
  for (const bad of [
    "javascript:alert(1)",
    "data:text/html,x",
    "/api/v1/run",
    "https://a@b.example",
    "mailto:a@b.c",
    "//x.example",
  ]) {
    expect(safeLink(bad)).toBeUndefined()
    expect(first(`[go](${bad})`)).not.toContain("link")
  }
  expect(first("<https://x.example/a>")).toBe("<link>https://x.example/a</>")
})

test("a picture is its words and HTML is text", () => {
  expect(first("![a cat](https://x.example/p.png)")).toBe("a cat")
  expect(first("<img src=x onerror=alert(1)>")).toBe("<img src=x onerror=alert(1)>")
})

test("blocks are read", () => {
  expect(kinds(parseMarkdown("# A\ntext\n\n---\n> q\n> r\n\n```js\n*x*\n\n```\nend"))).toEqual([
    "heading",
    "paragraph",
    "rule",
    "quote",
    "code",
    "paragraph",
  ])
  expect(parseMarkdown("```\n*x*\n\ny\n```")).toEqual([{ type: "code", text: "*x*\n\ny" }])
})

test("lists nest and keep their first number", () => {
  const [list, after] = parseMarkdown("3. a\n   - b\n   - c\n4. d\n\n5. e\n\nafter")
  expect(list).toMatchObject({ type: "list", ordered: true, start: 3 })
  if (list?.type !== "list") throw new Error("no list")
  expect(list.items).toHaveLength(3)
  expect(list.items[0]?.[1]).toMatchObject({ type: "list", ordered: false })
  expect(after?.type).toBe("paragraph")
})

test("hostile text ends soon", () => {
  const at = performance.now()
  for (const part of ["*", "**a", "_a", "[", "![", "`", "> ", "- ", "~~a ", "[a](", "<https://", "1. ", "*a_b~~"])
    parseMarkdown(part.repeat(Math.floor(20_000 / part.length)))
  for (const part of ["- ", "> "])
    parseMarkdown(Array.from({ length: 200 }, (_, i) => " ".repeat(i) + part + "x").join("\n"))
  expect(performance.now() - at).toBeLessThan(5000)
})

test("one long line does not stop the panel", () => {
  const n = 20_000
  for (const text of [
    `${"[".repeat(n - 1)}]`,
    `${"![".repeat(n / 2 - 1)}]`,
    `# a${"\t".repeat(n - 4)}b`,
    `# a${" #".repeat(n / 2 - 4)} b`,
    `\` ${"a".repeat(n - 4)}\``,
  ]) {
    const at = performance.now()
    parseMarkdown(text)
    expect(performance.now() - at).toBeLessThan(1000)
  }
})

test("a heading drops only the signs that close it", () => {
  const words = (src: string) => parseMarkdown(src)[0]
  expect(words("## Offers ##  ")).toEqual({ type: "heading", level: 2, children: [{ type: "text", text: "Offers" }] })
  expect(words("# C#")).toEqual({ type: "heading", level: 1, children: [{ type: "text", text: "C#" }] })
  expect(words("# #")).toEqual({ type: "heading", level: 1, children: [] })
})

test("a bracket that is no link leaves the next link alone", () => {
  expect(first("[[x] [go](https://x.example/a)")).toBe("[[x] <link>go</>")
})
