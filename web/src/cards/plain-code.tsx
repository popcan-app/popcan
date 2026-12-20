import type { CodeBlockLabels } from "@popcan/ui"

const heights = { sm: "max-h-40", md: "max-h-80", lg: "max-h-[32rem]", none: "" } as const

export const codeBlockLabels: CodeBlockLabels = { label: "", moreLines: () => "" }

export interface PlainCodeProps {
  code?: string
  label?: string
  maxHeight?: keyof typeof heights
  maxLines?: number
  moreLines?: (count: number) => string
}

/** Cuts code to its first lines and counts the rest. */
export function firstLines(code: string, max: number): { shown: string; hidden: number } {
  const lines = code.replace(/(?:\r\n|\r|\n)$/, "").split(/\r\n|\r|\n/)
  const keep = Math.max(0, Math.floor(max))
  return { shown: lines.slice(0, keep).join("\n"), hidden: Math.max(0, lines.length - keep) }
}

/** The kit's code block for cards whose budget has no room for grammars and tabs: plain text, still capped. */
export function CodeBlock({ code = "", label, maxHeight = "md", maxLines = 2000, moreLines }: PlainCodeProps) {
  const { shown, hidden } = firstLines(code, maxLines)
  return (
    <div
      role="region"
      aria-label={label}
      tabIndex={0}
      className={`min-w-0 overflow-auto rounded-lg bg-surface-2 p-3 ${heights[maxHeight]}`}
    >
      <pre dir="ltr" className="min-w-0 font-mono text-xs/5 whitespace-pre">
        {shown}
      </pre>
      {hidden > 0 && moreLines && (
        <p className="pt-1 font-sans text-xs text-muted-foreground tabular-nums">{moreLines(hidden)}</p>
      )}
    </div>
  )
}
