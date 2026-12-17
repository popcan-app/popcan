import { createElement, Fragment, useMemo, type ReactNode } from "react"
import { parseMarkdown, type Block, type Inline } from "./markdown"

function inline(nodes: readonly Inline[]): ReactNode {
  return nodes.map((n, i) => {
    const key = `${i}-${n.type}`
    switch (n.type) {
      case "text":
        return <Fragment key={key}>{n.text}</Fragment>
      case "code":
        return (
          <code key={key} className="rounded-sm bg-muted px-1 font-mono text-[0.9em]">
            {n.text}
          </code>
        )
      case "break":
        return <br key={key} />
      case "link":
        return (
          <Fragment key={key}>
            <a
              href={n.href}
              target="_blank"
              rel="noopener noreferrer nofollow"
              referrerPolicy="no-referrer"
              className="text-primary underline underline-offset-2"
            >
              {inline(n.children)}
            </a>{" "}
            <bdi className="text-xs text-muted-foreground">({n.host})</bdi>
          </Fragment>
        )
      default:
        return createElement(n.type, { key }, inline(n.children))
    }
  })
}

function drawn(blocks: readonly Block[]): ReactNode {
  return blocks.map((b, i) => {
    const key = `${i}-${b.type}`
    switch (b.type) {
      case "heading":
        return createElement(
          b.level <= 2 ? "h2" : "h3",
          { key, className: b.level <= 2 ? "text-base font-semibold" : "text-sm font-semibold", dir: "auto" },
          inline(b.children),
        )
      case "paragraph":
        return (
          <p key={key} dir="auto">
            {inline(b.children)}
          </p>
        )
      case "code":
        return (
          <pre key={key} className="overflow-x-auto rounded-lg bg-muted p-2.5 font-mono text-xs" dir="ltr">
            {b.text}
          </pre>
        )
      case "quote":
        return (
          <blockquote key={key} className="grid min-w-0 gap-2 border-s-2 border-border ps-3 text-muted-foreground">
            {drawn(b.blocks)}
          </blockquote>
        )
      case "rule":
        return <hr key={key} className="border-border" />
      default: {
        const items = Array.from(b.items, (inside, n) => ({ key: `item-${n}`, blocks: inside })).map((item) => (
          <li key={item.key} className="min-w-0">
            <div className="grid min-w-0 gap-1">{drawn(item.blocks)}</div>
          </li>
        ))
        return b.ordered ? (
          <ol key={key} start={b.start} className="grid min-w-0 list-decimal gap-1 ps-5">
            {items}
          </ol>
        ) : (
          <ul key={key} className="grid min-w-0 list-disc gap-1 ps-5">
            {items}
          </ul>
        )
      }
    }
  })
}

/** Markdown from an agent as plain elements: no HTML, no pictures, and a link shows where it leads. */
export function MarkdownView({ text }: { text: string }) {
  const blocks = useMemo(() => parseMarkdown(text), [text])
  return <div className="grid max-w-prose min-w-0 gap-2 text-sm [overflow-wrap:anywhere]">{drawn(blocks)}</div>
}
