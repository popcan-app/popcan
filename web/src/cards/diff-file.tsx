import { DiffView } from "@popcan/ui"
import { t, type MessageKey } from "../i18n"
import { keepDiffMode, readDiffMode } from "./diff-mode"
import type { CardProblem, ChangedFile, FileState } from "./skill-diff-model"

const fileStates: Record<FileState, MessageKey> = {
  added: "cards.diff.file.added",
  modified: "cards.diff.file.modified",
  deleted: "cards.diff.file.deleted",
}

const moreLines = (count: number) => t("ui.diffView.moreLines", { count })

/** One changed file, its lines word by word, unified or side by side as the owner last picked. */
export function ChangedFileView({ file, open }: { file: ChangedFile; open: boolean }) {
  return (
    <details open={open} className="min-w-0">
      <summary className="min-w-0 cursor-pointer py-1 text-sm">
        <span dir="ltr" className="font-mono text-xs [overflow-wrap:anywhere]">
          {file.path}
        </span>{" "}
        <span className="text-xs text-muted-foreground tabular-nums">
          {t(fileStates[file.status])} · {t("cards.diff.file.lines", { added: file.added, removed: file.removed })}
        </span>
      </summary>
      <div className="grid min-w-0 gap-1">
        <DiffView
          label={t("cards.diff.file.label", { name: file.path })}
          lines={file.lines}
          maxHeight="lg"
          words
          defaultMode={readDiffMode()}
          onModeChange={(mode) => keepDiffMode(mode)}
          empty={t("cards.diff.file.empty")}
          addedLabel={t("ui.diffView.addedLabel")}
          removedLabel={t("ui.diffView.removedLabel")}
          moreLines={moreLines}
          modeLabel={t("ui.diffView.modeLabel")}
          unifiedLabel={t("ui.diffView.unifiedLabel")}
          splitLabel={t("ui.diffView.splitLabel")}
        />
        {file.cut && <p className="text-xs text-muted-foreground">{t("cards.diff.file.cut")}</p>}
      </div>
    </details>
  )
}

export function ProblemList({ problems }: { problems: readonly CardProblem[] }) {
  if (problems.length === 0) return null
  return (
    <ul className="grid min-w-0 gap-1 text-sm">
      {problems.map((p) => (
        <li key={p.id} className="min-w-0 [overflow-wrap:anywhere]">
          {p.where && (
            <code dir="ltr" className="font-mono text-xs text-muted-foreground">
              {p.where}{" "}
            </code>
          )}
          <bdi className={p.error ? "text-danger" : undefined}>{p.message}</bdi>
        </li>
      ))}
    </ul>
  )
}

export function Lines({ items }: { items: readonly string[] }) {
  return (
    <ul className="grid min-w-0 list-disc gap-0.5 ps-5 text-sm">
      {[...new Set(items)].map((x) => (
        <li key={x} dir="auto" className="min-w-0 [overflow-wrap:anywhere]">
          {x}
        </li>
      ))}
    </ul>
  )
}
