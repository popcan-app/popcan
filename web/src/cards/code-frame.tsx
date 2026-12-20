import { Tag } from "@popcan/ui"
import type { ReactNode } from "react"
import { t } from "../i18n"
import { AsOf } from "./card-link"
import type { CodeData } from "./code-model"

/** What every code card shows around the code itself. */
export function CodeFrame({ read, children }: { read: CodeData; children: ReactNode }) {
  return (
    <section className="grid min-w-0 gap-2 p-3" aria-label={t("cards.code.title", { path: read.path })}>
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <h3 dir="ltr" className="min-w-0 flex-1 font-mono text-sm font-semibold [overflow-wrap:anywhere]">
          {read.path}
        </h3>
        <Tag tone="neutral">{read.main ? t("cards.code.main") : t("cards.code.draft")}</Tag>
      </div>
      {read.firstLine > 1 && (
        <p className="text-xs text-muted-foreground">{t("cards.code.from", { line: read.firstLine })}</p>
      )}
      {children}
      {read.cut && <p className="text-xs text-muted-foreground">{t("cards.code.cut")}</p>}
      <AsOf at={read.readAt} />
    </section>
  )
}
