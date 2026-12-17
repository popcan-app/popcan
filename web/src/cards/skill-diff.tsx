import { DiffView, Tag } from "@popcan/ui"
import { useMemo } from "react"
import { t, type MessageKey } from "../i18n"
import { AsOf, CardLink } from "./card-link"
import type { CardProps } from "./card-props"
import {
  readSkillDiff,
  type ChangedFile,
  type FileState,
  type SkillDiffData,
  type SkillDiffState,
} from "./skill-diff-model"
import { Unreadable } from "./unreadable"

const OPEN_FILES = 3

const states: Record<SkillDiffState, MessageKey> = {
  saved: "cards.diff.state.saved",
  unsaved: "cards.diff.state.unsaved",
  applied: "cards.diff.state.applied",
  review: "cards.diff.state.review",
  refused: "cards.diff.state.refused",
  diff: "cards.diff.state.diff",
}

const tones = {
  saved: "neutral",
  unsaved: "danger",
  applied: "ok",
  review: "warn",
  refused: "danger",
  diff: "neutral",
} as const

const fileStates: Record<FileState, MessageKey> = {
  added: "cards.diff.file.added",
  modified: "cards.diff.file.modified",
  deleted: "cards.diff.file.deleted",
}

const moreLines = (count: number) => t("ui.diffView.moreLines", { count })

function File({ file, open }: { file: ChangedFile; open: boolean }) {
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
          empty={t("cards.diff.file.empty")}
          addedLabel={t("ui.diffView.addedLabel")}
          removedLabel={t("ui.diffView.removedLabel")}
          moreLines={moreLines}
        />
        {file.cut && <p className="text-xs text-muted-foreground">{t("cards.diff.file.cut")}</p>}
      </div>
    </details>
  )
}

function Lines({ items }: { items: readonly string[] }) {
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

function Checks({ data }: { data: SkillDiffData }) {
  if (!data.checked) return null
  return (
    <div className="grid min-w-0 gap-1.5">
      <p className="flex min-w-0 flex-wrap gap-1.5">
        <Tag tone={data.problems.some((p) => p.error) ? "danger" : data.problems.length > 0 ? "warn" : "ok"}>
          {data.problems.length === 0
            ? t("cards.diff.checks.clean")
            : t("cards.diff.checks.found", { count: data.problems.length + data.moreProblems })}
        </Tag>
        <Tag tone={data.tests === "passed" ? "ok" : data.tests === "failed" ? "danger" : "neutral"}>
          {data.tests === "passed"
            ? t("cards.diff.tests.passed")
            : data.tests === "failed"
              ? t("cards.diff.tests.failed")
              : t("cards.diff.tests.notRun")}
        </Tag>
      </p>
      {data.problems.length > 0 && (
        <ul className="grid min-w-0 gap-1 text-sm">
          {data.problems.map((p) => (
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
      )}
      {data.failedTests.length > 0 && <Lines items={data.failedTests} />}
    </div>
  )
}

/** What a skill's draft changes and how it did. It only shows: applying stays with the tools and the owner's review. */
export function SkillDiffCard({ data, open, panel }: CardProps) {
  const read = useMemo(() => readSkillDiff(data), [data])
  if (!read) return <Unreadable />
  return (
    <section className="grid min-w-0 gap-3 p-3" aria-label={t("cards.diff.title", { name: read.slug })}>
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <h3 dir="auto" className="min-w-0 flex-1 font-mono text-sm font-semibold [overflow-wrap:anywhere]">
          {read.slug}
        </h3>
        <Tag tone={tones[read.state]}>{t(states[read.state])}</Tag>
      </div>
      {read.state === "review" && <p className="text-sm">{t("cards.diff.review")}</p>}
      {read.reasons.length > 0 && <Lines items={read.reasons} />}
      <Checks data={read} />
      {read.files.map((f, i) => (
        <File key={f.path} file={f} open={i < OPEN_FILES} />
      ))}
      {read.files.length === 0 && read.state !== "unsaved" && (
        <p className="text-sm text-muted-foreground">{t("cards.diff.noFiles")}</p>
      )}
      {read.moreFiles > 0 && (
        <p className="text-sm text-muted-foreground">{t("cards.diff.moreFiles", { count: read.moreFiles })}</p>
      )}
      <CardLink link={read.link} open={open} panel={panel}>
        {t("cards.open")}
      </CardLink>
      <AsOf at={read.readAt} />
    </section>
  )
}
