import { createElement, Fragment, useMemo, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../../lib/utils"
import { CodeBlock } from "../../data-display/code-block"
import { parseMarkdown, type Block, type Inline } from "./markdown"

export interface MarkdownViewLabels {
  codeLabel: string
  copyLabel: string
  copiedLabel: string
  moreLines: (count: number) => string
}

export const markdownViewLabels: MarkdownViewLabels = {
  codeLabel: "Code",
  copyLabel: "Copy",
  copiedLabel: "Copied",
  moreLines: (count) => (count === 1 ? "1 more line" : `${count} more lines`),
}

export type MarkdownHeading = "h2" | "h3" | "h4"

const deeper = { h2: "h3", h3: "h4", h4: "h5" } as const

export interface MarkdownViewProps extends Omit<ComponentProps<"div">, "children"> {
  text: string
  headingAs?: MarkdownHeading
  codeLabel?: string
  onCopyCode?: (code: string) => void
  copiedCode?: string
  copyLabel?: string
  copiedLabel?: string
  moreLines?: (count: number) => string
}

interface DrawOptions extends MarkdownViewLabels {
  headingAs: MarkdownHeading
  onCopyCode?: (code: string) => void
  copiedCode?: string
}

function inline(nodes: readonly Inline[]): ReactNode {
  return nodes.map((n, i) => {
    const key = `${i}-${n.type}`
    switch (n.type) {
      case "text":
        return <Fragment key={key}>{n.text}</Fragment>
      case "code":
        return (
          <code key={key} data-slot="markdown-code" className="rounded-sm bg-muted px-1 font-mono text-[0.9em]">
            {n.text}
          </code>
        )
      case "break":
        return <br key={key} />
      case "link":
        return (
          <Fragment key={key}>
            <a
              data-slot="markdown-link"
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

function drawn(blocks: readonly Block[], options: DrawOptions): ReactNode {
  return blocks.map((b, i) => {
    const key = `${i}-${b.type}`
    switch (b.type) {
      case "heading":
        return createElement(
          b.level <= 2 ? options.headingAs : deeper[options.headingAs],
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
          <CodeBlock
            key={key}
            code={b.text}
            language={b.lang}
            label={options.codeLabel}
            maxHeight="lg"
            onCopy={options.onCopyCode}
            copied={options.copiedCode !== undefined && options.copiedCode === b.text}
            copyLabel={options.copyLabel}
            copiedLabel={options.copiedLabel}
            moreLines={options.moreLines}
          />
        )
      case "quote":
        return (
          <blockquote key={key} className="grid min-w-0 gap-2 border-s-2 border-border ps-3 text-muted-foreground">
            {drawn(b.blocks, options)}
          </blockquote>
        )
      case "rule":
        return <hr key={key} className="border-border" />
      default: {
        const items = Array.from(b.items, (inside, n) => ({ key: `item-${n}`, blocks: inside })).map((item) => (
          <li key={item.key} className="min-w-0">
            <div className="grid min-w-0 gap-1">{drawn(item.blocks, options)}</div>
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

function MarkdownView({
  text,
  headingAs = "h3",
  codeLabel = markdownViewLabels.codeLabel,
  onCopyCode,
  copiedCode,
  copyLabel = markdownViewLabels.copyLabel,
  copiedLabel = markdownViewLabels.copiedLabel,
  moreLines = markdownViewLabels.moreLines,
  className,
  ...props
}: MarkdownViewProps) {
  const blocks = useMemo(() => parseMarkdown(text), [text])
  return (
    <div
      data-slot="markdown-view"
      className={cn("grid max-w-prose min-w-0 gap-2 text-sm [overflow-wrap:anywhere]", className)}
      {...props}
    >
      {drawn(blocks, { headingAs, codeLabel, onCopyCode, copiedCode, copyLabel, copiedLabel, moreLines })}
    </div>
  )
}

export { MarkdownView }
