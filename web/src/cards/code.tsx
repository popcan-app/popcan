import { CodeBlock } from "@popcan/ui"
import { useMemo } from "react"
import { t } from "../i18n"
import { useCopied } from "../lib/clipboard"
import type { CardProps } from "./card-props"
import { CodeFrame } from "./code-frame"
import { readCode } from "./code-model"
import { Unreadable } from "./unreadable"

const moreLines = (count: number) => t("ui.codeBlock.moreLines", { count })

/** A file the agent read, highlighted. It only shows; in the panel its code can be copied. */
export function CodeCard({ data, panel }: CardProps) {
  const read = useMemo(() => readCode(data), [data])
  const { copied, onCopy } = useCopied()
  if (!read) return <Unreadable />
  return (
    <CodeFrame read={read}>
      <CodeBlock
        code={read.code}
        language={read.language}
        label={t("cards.code.title", { path: read.path })}
        lineNumbers={read.firstLine === 1}
        maxHeight="lg"
        moreLines={moreLines}
        {...(panel && onCopy ? { onCopy } : {})}
        copied={copied === read.code}
        copyLabel={t("common.action.copy")}
        copiedLabel={t("ui.chatThread.copiedCodeLabel")}
      />
    </CodeFrame>
  )
}
