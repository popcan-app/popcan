import { Button, InspectorGroup, LoadError, Tag } from "@popcan/ui"
import { Play } from "lucide-react"
import { useState } from "react"
import { skillsSourceRun, skillsSources, type Skill } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { sourceLine, startError, type SourceLine } from "./skills-sources-model"

/** The sources of a widget module: how fresh each one is, why the last try failed, and a way to run it now. */
export function SkillSources({ skill, onRan }: { skill: Skill; onRan: () => void }) {
  const now = useNow(15_000)
  const list = useQuery(
    `skill-sources:${skill.slug}:${skill.treeHash}`,
    () => skillsSources({ slug: skill.slug }),
    5000,
  )
  const [starting, setStarting] = useState<string>()
  const [error, setError] = useState<string>()
  const run = (source: string) => {
    setStarting(source)
    setError(undefined)
    skillsSourceRun({ slug: skill.slug, source })
      .then(onRan)
      .catch((err: unknown) => setError(startError(err)))
      .finally(() => {
        setStarting(undefined)
        list.reload()
      })
  }
  return (
    <InspectorGroup title={t("skillsp.sources.title")}>
      <div className="grid min-w-0 gap-2">
        {list.error && !list.data && (
          <LoadError {...kitProps.loadError} title={t("skillsp.sources.failed")} onRetry={list.reload} />
        )}
        {(list.data ?? []).map((s) => {
          const line = sourceLine(s, now)
          return (
            <SourceRow
              key={line.name}
              line={line}
              starting={starting === line.name}
              disabled={starting !== undefined}
              onRun={() => run(line.name)}
            />
          )
        })}
        {error && (
          <p role="alert" className="text-sm text-danger">
            {error}
          </p>
        )}
      </div>
    </InspectorGroup>
  )
}

export function SourceRow({
  line,
  starting,
  disabled,
  onRun,
}: {
  line: SourceLine
  starting: boolean
  disabled: boolean
  onRun: () => void
}) {
  return (
    <div className="grid min-w-0 gap-1 rounded-lg bg-surface p-2.5 inset-ring inset-ring-border">
      <div className="flex min-w-0 items-center gap-2">
        <b className="min-w-0 flex-1 truncate font-mono text-sm">{line.name}</b>
        <Tag tone={line.tone}>{line.state}</Tag>
      </div>
      <p className="text-xs text-muted-foreground">{line.every}</p>
      <p className="text-xs text-muted-foreground">{line.last}</p>
      <p className="text-xs text-muted-foreground">{line.next}</p>
      {line.error && <p className="text-xs text-warn">{line.error}</p>}
      <Button
        size="sm"
        variant="flat"
        className="justify-self-start"
        aria-label={t("skillsp.sources.runNow", { source: line.name })}
        loading={starting}
        disabled={!line.canRun || disabled}
        onClick={onRun}
      >
        <Play aria-hidden />
        {t("skillsp.run")}
      </Button>
    </div>
  )
}
