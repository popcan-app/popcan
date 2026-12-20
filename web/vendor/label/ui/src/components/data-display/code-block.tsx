import { useMemo, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "../tabs"
import { Tag } from "../tag"
import { HighlightedLine } from "./code-highlight"
import { CopyButton } from "./copy-button"
import { highlightCode, type HighlightToken } from "./highlight"
import { splitLines } from "./text"

export interface CodeSnippet {
  id: string
  label: string
  code: string
  language?: string
}

const heights = { sm: "max-h-40", md: "max-h-80", lg: "max-h-[32rem]", none: "" } as const

export interface CodeBlockLabels {
  label: string
  moreLines: (count: number) => string
}

export const codeBlockLabels: CodeBlockLabels = {
  label: "Code",
  moreLines: (count) => (count === 1 ? "1 more line" : `${count} more lines`),
}

export interface CodeBlockProps extends Omit<ComponentProps<"div">, "title" | "onCopy"> {
  code?: string
  language?: string
  snippets?: readonly CodeSnippet[]
  value?: string
  defaultValue?: string
  onValueChange?: (id: string) => void
  title?: ReactNode
  label?: string
  lineNumbers?: boolean
  wrap?: boolean
  maxHeight?: keyof typeof heights
  maxLines?: number
  onCopy?: (code: string) => void
  copied?: boolean
  copyLabel?: string
  copiedLabel?: string
  moreLines?: (count: number) => string
}

interface CodeLinesProps {
  code: string
  language?: string
  lineNumbers: boolean
  wrap: boolean
  maxLines: number
  moreLines: (count: number) => string
  label: string
  height: string
}

function codeRows(code: string, language: string | undefined, maxLines: number) {
  const highlighted = highlightCode(code, language, { maxLines })
  if (highlighted) return { tokens: highlighted.lines, hidden: highlighted.hidden }
  const { lines, hidden } = splitLines(code, { maxLines })
  return { tokens: lines.map((line): HighlightToken[] => [{ text: line }]), hidden }
}

function CodeLines({ code, language, lineNumbers, wrap, maxLines, moreLines, label, height }: CodeLinesProps) {
  const { tokens, hidden } = useMemo(() => codeRows(code, language, maxLines), [code, language, maxLines])
  const rows = tokens.map((line, position) => ({ number: position + 1, line }))
  const gutter = `${String(tokens.length).length + 1}ch`
  return (
    <div
      data-slot="code-block-body"
      role="region"
      aria-label={label}
      tabIndex={0}
      className={cn(
        "min-w-0 overflow-auto bg-surface-2 py-2 outline-hidden [scrollbar-width:thin] focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring",
        height,
      )}
    >
      <pre dir="ltr" className="min-w-0 font-mono text-xs/5">
        <code className={cn("grid min-w-0", !wrap && "w-max min-w-full")}>
          {rows.map(({ number, line }) => (
            <span key={number} data-slot="code-line" className="flex min-h-5 min-w-0">
              {lineNumbers && (
                <span
                  aria-hidden
                  className={cn(
                    "shrink-0 bg-surface-2 ps-3 pe-3 text-end text-muted-foreground tabular-nums select-none",
                    !wrap && "sticky start-0",
                  )}
                  style={{ minWidth: gutter }}
                >
                  {number}
                </span>
              )}
              <span
                className={cn(
                  "min-w-0 flex-1 pe-3",
                  !lineNumbers && "ps-3",
                  wrap ? "whitespace-pre-wrap [overflow-wrap:anywhere]" : "whitespace-pre",
                )}
              >
                <HighlightedLine tokens={line} />
              </span>
            </span>
          ))}
        </code>
      </pre>
      {hidden > 0 && (
        <p data-slot="code-block-more" className="px-3 pt-1 font-sans text-xs text-muted-foreground tabular-nums">
          {moreLines(hidden)}
        </p>
      )}
    </div>
  )
}

function CodeBlock({
  code,
  language,
  snippets,
  value,
  defaultValue,
  onValueChange,
  title,
  label = codeBlockLabels.label,
  lineNumbers = false,
  wrap = false,
  maxHeight = "md",
  maxLines = 2000,
  onCopy,
  copied = false,
  copyLabel,
  copiedLabel,
  moreLines = codeBlockLabels.moreLines,
  className,
  ...props
}: CodeBlockProps) {
  const list: readonly CodeSnippet[] =
    snippets && snippets.length > 0 ? snippets : [{ id: "code", label, code: code ?? "", language }]
  const [current, setCurrent] = useControllable(value, defaultValue ?? list[0]?.id ?? "", onValueChange)
  const active = list.find((snippet) => snippet.id === current) ?? list[0]
  const tabbed = list.length > 1
  const shownLanguage = active?.language
  const lines = { lineNumbers, wrap, maxLines, moreLines, height: heights[maxHeight] }

  const hasHeader = Boolean(title || shownLanguage || onCopy || tabbed)
  const header = hasHeader && (
    <div data-slot="code-block-header" className="flex min-h-9 min-w-0 flex-wrap items-center gap-2 px-2 py-1">
      {title && <div className="min-w-0 flex-1 truncate ps-1 text-xs font-medium">{title}</div>}
      {tabbed && (
        <TabsList aria-label={label} className={cn(!title && "flex-1")}>
          {list.map((snippet) => (
            <TabsTrigger key={snippet.id} value={snippet.id} className="min-h-6 px-2 text-xs">
              {snippet.label}
            </TabsTrigger>
          ))}
        </TabsList>
      )}
      {!title && !tabbed && <span className="flex-1" />}
      {shownLanguage && (
        <Tag size="sm" tone="outline" className="font-mono">
          {shownLanguage}
        </Tag>
      )}
      {onCopy && active && (
        <CopyButton
          copied={copied}
          copyLabel={copyLabel}
          copiedLabel={copiedLabel}
          onClick={() => onCopy(active.code)}
        />
      )}
    </div>
  )

  return (
    <div
      data-slot="code-block"
      className={cn(
        "flex min-w-0 flex-col overflow-hidden rounded-lg bg-surface inset-ring inset-ring-border",
        className,
      )}
      {...props}
    >
      {tabbed ? (
        <Tabs value={current} onValueChange={setCurrent} className="min-w-0 gap-0">
          {header}
          {list.map((snippet) => (
            <TabsContent key={snippet.id} value={snippet.id}>
              <CodeLines code={snippet.code} language={snippet.language} label={snippet.label} {...lines} />
            </TabsContent>
          ))}
        </Tabs>
      ) : (
        <>
          {header}
          <CodeLines code={active?.code ?? ""} language={shownLanguage} label={label} {...lines} />
        </>
      )}
    </div>
  )
}

export { CodeBlock }
