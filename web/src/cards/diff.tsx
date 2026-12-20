import { Tag } from "@popcan/ui"
import { useMemo } from "react"
import { t } from "../i18n"
import { AsOf } from "./card-link"
import type { CardProps } from "./card-props"
import { ChangedFileView, Lines, ProblemList } from "./diff-file"
import { readDiff } from "./diff-model"
import { Unreadable } from "./unreadable"

const OPEN_FILES = 3

/** What an edit of the workspace changed in the files it named. It only shows: applying stays with the tools and the owner. */
export function DiffCard({ data }: CardProps) {
  const read = useMemo(() => readDiff(data), [data])
  if (!read) return <Unreadable />
  const errors = read.problems.some((p) => p.error)
  return (
    <section className="grid min-w-0 gap-3 p-3" aria-label={t("cards.edit.title")}>
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <h3 className="min-w-0 flex-1 text-sm font-semibold">{t("cards.edit.title")}</h3>
        <Tag tone={errors ? "danger" : read.problems.length > 0 ? "warn" : "ok"}>
          {read.problems.length === 0
            ? t("cards.diff.checks.clean")
            : t("cards.diff.checks.found", { count: read.problems.length + read.moreProblems })}
        </Tag>
      </div>
      <p className="text-sm text-muted-foreground">
        {t("cards.edit.changed", { count: read.changed })} {t("cards.edit.note")}
      </p>
      <ProblemList problems={read.problems} />
      {read.conflicts.length > 0 && (
        <div className="grid min-w-0 gap-1">
          <p className="text-sm text-warn">{t("cards.edit.conflicts")}</p>
          <Lines items={read.conflicts} />
        </div>
      )}
      {read.files.map((f, i) => (
        <ChangedFileView key={f.path} file={f} open={i < OPEN_FILES} />
      ))}
      {read.files.length === 0 && <p className="text-sm text-muted-foreground">{t("cards.diff.noFiles")}</p>}
      {read.moreFiles > 0 && (
        <p className="text-sm text-muted-foreground">{t("cards.diff.moreFiles", { count: read.moreFiles })}</p>
      )}
      <AsOf at={read.readAt} />
    </section>
  )
}
