import { useMemo, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { highlightCode, type HighlightTone, type HighlightToken } from "./highlight"
import { revealInvisibles } from "./text"

const toneClass: Record<HighlightTone, string> = {
  keyword: "text-agent",
  string: "text-ok",
  literal: "text-primary",
  comment: "text-muted-foreground italic",
  function: "text-primary",
  type: "text-warn",
  invalid: "text-danger",
}

function Visible({ text }: { text: string }): ReactNode {
  const segments = revealInvisibles(text)
  if (segments.length === 1 && !segments[0]?.hidden) return text
  return segments.map((segment) =>
    segment.hidden ? (
      <span
        key={segment.start}
        data-slot="code-invisible"
        title={segment.hidden}
        className="mx-px rounded-xs bg-warn-soft px-0.5 text-2xs text-warn"
      >
        {segment.hidden}
      </span>
    ) : (
      segment.text
    ),
  )
}

function HighlightedLine({ tokens }: { tokens: readonly HighlightToken[] }) {
  let at = 0
  const placed = tokens.map((token) => {
    const item = { token, at }
    at += token.text.length
    return item
  })
  return placed.map(({ token, at: start }) =>
    token.tone ? (
      <span key={start} data-tone={token.tone} className={toneClass[token.tone]}>
        <Visible text={token.text} />
      </span>
    ) : (
      <Visible key={start} text={token.text} />
    ),
  )
}

export interface CodeHighlightProps extends Omit<ComponentProps<"code">, "children"> {
  code: string
  language?: string
  maxLength?: number
}

function CodeHighlight({ code, language, maxLength, className, ...props }: CodeHighlightProps) {
  const highlighted = useMemo(
    () =>
      highlightCode(code, language, {
        maxLength,
        maxLines: Number.POSITIVE_INFINITY,
      }),
    [code, language, maxLength],
  )
  return (
    <code
      data-slot="code-highlight"
      data-language={highlighted ? language : undefined}
      className={cn("font-mono", className)}
      {...props}
    >
      {highlighted ? (
        highlighted.lines
          .map((tokens, number) => ({ tokens, number }))
          .map(({ tokens, number }) => (
            <span key={number}>
              {number > 0 && "\n"}
              <HighlightedLine tokens={tokens} />
            </span>
          ))
      ) : (
        <Visible text={code} />
      )}
    </code>
  )
}

export { CodeHighlight, HighlightedLine }
