import { useMemo } from "react"
import { t } from "../i18n"
import type { CardProps } from "./card-props"
import { CodeFrame } from "./code-frame"
import { readCode } from "./code-model"
import { Unreadable } from "./unreadable"

/** The code card for hosts of MCP Apps: the same file as plain text, since highlighting does not fit a card's page. */
export function PlainCodeCard({ data }: CardProps) {
  const read = useMemo(() => readCode(data), [data])
  if (!read) return <Unreadable />
  return (
    <CodeFrame read={read}>
      <pre
        dir="ltr"
        role="region"
        aria-label={t("cards.code.title", { path: read.path })}
        tabIndex={0}
        className="max-h-[32rem] min-w-0 overflow-auto rounded-lg bg-surface-2 p-3 font-mono text-xs/5 whitespace-pre"
      >
        {read.code}
      </pre>
    </CodeFrame>
  )
}
